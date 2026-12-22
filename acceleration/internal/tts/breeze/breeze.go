// Package breeze implements the tts.TTS contract against the streaming Breeze TTS 2
// deployment in acceleration/deploy/breeze-tts-2.
//
// The wire protocol is the one the S2 Pro deployment speaks, so this is that provider with
// a different flush: a JSON handshake, then text frames in and binary PCM16 frames out,
// with deltas accumulated per synthesis id and generation starting on flush.
//
// What Breeze adds is expressiveness at both ends. It acts a bracketed direction rather
// than reading it out, and it takes a sentence of plain English describing how the line
// should sound — or who should say it, since a voice here is a description rather than an
// id in somebody's library. The direction syntax is translated by the deployment, which is
// the only place the whole utterance is back in one piece.
package breeze

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// ProviderName is the stable name used in routing config and stats.
const ProviderName = "breeze"

// DefaultModel is the model the deployment serves.
const DefaultModel = "breeze-tts-2"

// DefaultSampleRate is the rate the deployment generates at.
const DefaultSampleRate = 24_000

// VocalEventPrompt is what a model writing for this voice is told about directing it.
//
// Unlike the ElevenLabs v3 socket, which takes any bracketed direction, Breeze performs a
// set of vocal events, so the ones named here are the ones to use rather than examples of
// an open form. How the line is delivered is steered by the session's voice description
// instead, which is set once and not per turn.
const VocalEventPrompt = "Your words are spoken by a voice that performs vocal events. " +
	"Write one in square brackets just before the words it applies to and it will be " +
	"acted rather than read out: [laugh], [sigh], [cough], [clears throat]. Stick to " +
	"those four. Use one where a person would naturally have done it, at most once or " +
	"twice a turn: a reply full of them sounds like a performance rather than a " +
	"conversation."

// Frame types, mirroring acceleration/deploy/breeze-tts-2/model/model.py.
const (
	messageReady  = "ready"
	messageFinal  = "final"
	messageError  = "error"
	controlText   = "text"
	controlFlush  = "flush"
	controlCancel = "cancel"
	controlClose  = "close"
)

// Options configures the provider. URL falls back to BREEZE_WS_URL and APIKey to
// BASETEN_API_KEY.
type Options struct {
	URL    string
	APIKey string
	Model  string
	// Voice describes the speaker in words, such as "a warm, thoughtful young woman with
	// a calm delivery". Breeze designs a voice from the description rather than looking
	// one up, so unlike every other provider here this is prose and not an id. Empty uses
	// the model's own voice.
	Voice string
	// ReferenceAudio clones a voice from a clip, with ReferenceText as its transcript.
	// Given alongside Voice, the clip decides who is speaking and the description how.
	ReferenceAudio string
	ReferenceText  string
	// SampleRate must match what the deployment generates; the handshake rejects a
	// mismatch rather than letting audio play back at the wrong speed.
	SampleRate int
	// HandshakeTimeout bounds the initial connect. Baseten cold starts can be slow, and
	// this deployment builds CUDA graphs on the way up.
	HandshakeTimeout time.Duration
	// DrainTimeout bounds how long Close waits for utterances still being generated.
	DrainTimeout time.Duration
	Logger       *slog.Logger
}

// clientMetadata is the opening frame that describes the audio stream.
type clientMetadata struct {
	SampleRate int    `json:"sample_rate"`
	Encoding   string `json:"encoding"`
}

// controlFrame is a text frame sent to the deployment.
type controlFrame struct {
	Type           string `json:"type"`
	ID             string `json:"id,omitempty"`
	Text           string `json:"text,omitempty"`
	Instruction    string `json:"instruction,omitempty"`
	ReferenceAudio string `json:"reference_audio,omitempty"`
	ReferenceText  string `json:"reference_text,omitempty"`
}

// serverMessage is a text frame sent by the deployment.
type serverMessage struct {
	Type             string  `json:"type"`
	ID               string  `json:"id"`
	Error            string  `json:"error"`
	Empty            bool    `json:"empty"`
	Cancelled        bool    `json:"cancelled"`
	SampleRate       int     `json:"sample_rate"`
	AudioDurationMs  float64 `json:"audio_duration_ms"`
	ProcessingTimeMs float64 `json:"processing_time_ms"`
}

// closeSendWait bounds event delivery during Close so a consumer that stopped reading
// cannot deadlock teardown before emitter.Close cancels blocked sends.
const closeSendWait = 250 * time.Millisecond

// utterance tracks one synthesis in flight. announced is allocated in track (immutable
// thereafter) and closed once Synthesize finishes or aborts flushing so fast server frames
// and disconnect settlement never race on it or overtake SynthesisStarted.
type utterance struct {
	tracker   *tts.Synthesis
	announced chan struct{}
	once      sync.Once
	started   atomic.Bool
	// flushed is guarded by TTS.mu; true once flush queued the utterance in t.order.
	flushed bool
}

type remainingUtterance struct {
	utterance *utterance
	flushed   bool
}

func (u *utterance) announce(started bool) {
	if u.announced != nil {
		u.once.Do(func() {
			if started {
				u.started.Store(true)
			}
			close(u.announced)
		})
	}
}

func (u *utterance) waitAnnounced(done <-chan struct{}) bool {
	if u.announced == nil {
		return true
	}
	select {
	case <-u.announced:
		return u.started.Load()
	default:
	}
	select {
	case <-u.announced:
		return u.started.Load()
	case <-done:
		return false
	}
}

func (u *utterance) waitAnnouncedWithin(wait time.Duration) bool {
	if u.announced == nil {
		return true
	}
	select {
	case <-u.announced:
		return u.started.Load()
	default:
	}
	if wait <= 0 {
		return false
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-u.announced:
		return u.started.Load()
	case <-timer.C:
		return false
	}
}

// TTS is a streaming Breeze TTS 2 text-to-speech session.
type TTS struct {
	options Options
	keys    *keypool.Pool
	logger  *slog.Logger
	emitter *tts.Emitter

	// requestMu serialises Start, Synthesize, Interrupt and Close so barge-in cannot race
	// with a concurrent flush and append a cancelled id into order. Always acquired before
	// writeMu and mu.
	requestMu sync.Mutex
	// writeMu serialises writes: a websocket connection allows only one writer.
	writeMu sync.Mutex

	mu       sync.Mutex
	conn     *websocket.Conn
	readDone chan struct{}
	cancel   context.CancelFunc
	// speaking tracks utterances the deployment has been asked to generate. Audio frames
	// carry no id, so the order the deployment finals in is what attributes them.
	speaking map[string]*utterance
	// order is the ids in the order they were flushed, so audio goes to the oldest.
	order    []string
	started  bool
	shutdown bool

	// done closes when Close begins so readers waiting on announced wake immediately.
	done     chan struct{}
	doneOnce sync.Once
	// drained is closed once nothing is in flight, so Close can wait for the tail.
	drained     chan struct{}
	drainedOnce sync.Once
	// failure is why the connection failed, nil while it has not.
	failure *tts.Error
}

// New validates the options and returns an unstarted provider.
func New(options Options) (*TTS, error) {
	if options.URL == "" {
		options.URL = os.Getenv("BREEZE_WS_URL")
	}
	if options.URL == "" {
		return nil, stack.Wrap(errors.New("breeze: websocket url is required (set BREEZE_WS_URL)"))
	}
	if !strings.HasPrefix(options.URL, "ws://") && !strings.HasPrefix(options.URL, "wss://") {
		return nil, stack.Wrap(fmt.Errorf("breeze: url must be ws:// or wss://, got %s", options.URL))
	}
	keys := keypool.FromEnv(options.APIKey, "BASETEN_API_KEY").Pin()
	if keys.Len() == 0 {
		return nil, stack.Wrap(errors.New("breeze: api key is required (set BASETEN_API_KEY)"))
	}
	options.APIKey = keys.Peek()
	if options.Model == "" {
		options.Model = DefaultModel
	}
	if options.SampleRate == 0 {
		options.SampleRate = DefaultSampleRate
	}
	if options.ReferenceText != "" && options.ReferenceAudio == "" {
		return nil, stack.Wrap(errors.New("breeze: reference text needs reference audio"))
	}
	if options.HandshakeTimeout == 0 {
		options.HandshakeTimeout = 60 * time.Second
	}
	if options.DrainTimeout == 0 {
		options.DrainTimeout = 30 * time.Second
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &TTS{
		options:  options,
		keys:     keys,
		logger:   logger.With("provider", ProviderName, "model", options.Model),
		emitter:  tts.NewEmitter(64),
		speaking: map[string]*utterance{},
		done:     make(chan struct{}),
		drained:  make(chan struct{}),
	}, nil
}

// Start dials the deployment and completes the metadata handshake. It returns once the
// server reports it is ready for text.
func (t *TTS) Start(ctx context.Context) error {
	t.requestMu.Lock()

	t.mu.Lock()
	if t.shutdown {
		t.mu.Unlock()
		t.requestMu.Unlock()
		return stack.Wrap(errors.New("breeze: session closed"))
	}
	if t.started {
		t.mu.Unlock()
		t.requestMu.Unlock()
		return stack.Wrap(errors.New("breeze: already started"))
	}
	t.started = true
	session, cancel := context.WithCancel(context.WithoutCancel(ctx))
	t.cancel = cancel
	t.mu.Unlock()

	dialCtx, cancelDial := context.WithCancel(ctx)
	stopSession := context.AfterFunc(session, cancelDial)
	dialer := &websocket.Dialer{HandshakeTimeout: t.options.HandshakeTimeout}
	conn, response, _, err := t.keys.Dial(dialCtx, dialer, func(key string) (string, http.Header) {
		return t.options.URL, http.Header{"Authorization": []string{"Api-Key " + key}}
	})
	if err != nil {
		stopSession()
		cancelDial()
		t.mu.Lock()
		if !t.shutdown {
			t.started = false
		}
		t.cancel = nil
		t.mu.Unlock()
		cancel()
		t.requestMu.Unlock()
		if response != nil {
			return stack.Wrap(fmt.Errorf("breeze: dial: %w (http %d)", err, response.StatusCode))
		}
		return stack.Wrap(fmt.Errorf("breeze: dial: %w", err))
	}

	err = t.handshake(dialCtx, conn)
	stopSession()
	cancelDial()
	if err != nil {
		// Close the unpublished connection after a failed handshake.
		_ = conn.Close()
		t.mu.Lock()
		if !t.shutdown {
			t.started = false
		}
		t.cancel = nil
		t.mu.Unlock()
		cancel()
		t.requestMu.Unlock()
		return err
	}

	t.mu.Lock()
	if t.shutdown {
		t.mu.Unlock()
		t.requestMu.Unlock()
		// Close arrived during the handshake.
		_ = conn.Close()
		return stack.Wrap(errors.New("breeze: session closed"))
	}
	ended := make(chan struct{})
	t.conn = conn
	t.readDone = ended
	t.mu.Unlock()
	t.requestMu.Unlock()

	t.emitter.Send(tts.Connected{Provider: ProviderName, Model: t.options.Model, At: time.Now()})
	goroutine.Go(ctx, func() {
		defer close(ended)
		t.readLoop(conn)
	})
	return nil
}

// Synthesize sends a text delta, and on a final request asks the deployment to say it.
func (t *TTS) Synthesize(request tts.Request) error {
	t.requestMu.Lock()

	current, opened, err := t.track(request)
	if err != nil {
		t.requestMu.Unlock()
		return err
	}

	if request.Text != "" {
		frame := controlFrame{Type: controlText, ID: current.tracker.ID, Text: request.Text}
		if err := t.writeFrame(frame); err != nil {
			if opened {
				t.forget(current.tracker.ID)
			}
			t.requestMu.Unlock()
			return stack.Wrap(fmt.Errorf("breeze: send text: %w", err))
		}
		current.tracker.AddText(request.Text)
	}
	if !request.Final {
		t.requestMu.Unlock()
		return nil
	}

	// Gate reader audio/final frames behind announced so fast responses never overtake
	// SynthesisStarted, while a failed flush write drops the utterance without emitting one.
	alreadyFlushed := t.flush(current)
	if err := t.writeFrame(t.flushFrame(current.tracker.ID, request)); err != nil {
		if !alreadyFlushed {
			t.forget(current.tracker.ID)
			current.announce(false)
		}
		t.requestMu.Unlock()
		return stack.Wrap(fmt.Errorf("breeze: flush: %w", err))
	}
	voice := t.voiceFor(request)
	t.requestMu.Unlock()

	if !alreadyFlushed {
		// Emit after releasing requestMu so Close cannot deadlock on requestMu if the
		// consumer stopped draining a full Events buffer.
		t.emitter.Send(tts.SynthesisStarted{
			SynthesisID: current.tracker.ID,
			Provider:    ProviderName,
			Model:       t.options.Model,
			Voice:       voice,
			At:          time.Now(),
		})
		current.announce(true)
	}
	return nil
}

// Interrupt cancels every utterance in flight. The deployment stops generating and
// finals each one as cancelled, so the caller still gets a complete accounting. An utterance
// not flushed yet is cancelled too, which drops its text there, and the deployment sends no
// final for it, so it is settled here as interrupted: text for its id after this is a new
// utterance, as it is on every other streaming voice.
func (t *TTS) Interrupt() error {
	t.requestMu.Lock()

	t.mu.Lock()
	ids := append([]string(nil), t.order...)
	var unflushed []*utterance
	for id, current := range t.speaking {
		if !slices.Contains(t.order, id) {
			unflushed = append(unflushed, current)
			delete(t.speaking, id)
		}
	}
	t.mu.Unlock()

	for _, current := range unflushed {
		ids = append(ids, current.tracker.ID)
	}
	var cancelErr error
	for _, id := range ids {
		if err := t.writeFrame(controlFrame{Type: controlCancel, ID: id}); err != nil {
			cancelErr = stack.Wrap(fmt.Errorf("breeze: cancel: %w", err))
			break
		}
	}
	t.requestMu.Unlock()

	t.mu.Lock()
	failure := t.failure
	t.mu.Unlock()
	for _, current := range unflushed {
		current.tracker.Fail(failure)
		t.emitter.Send(current.tracker.Complete(ProviderName, t.options.Model, true))
	}
	return cancelErr
}

// Events returns audio and synthesis boundaries.
func (t *TTS) Events() <-chan tts.Event { return t.emitter.Events() }

// Close waits for utterances still being generated, then tears down the connection.
func (t *TTS) Close() error {
	t.mu.Lock()
	if t.shutdown {
		t.mu.Unlock()
		return nil
	}
	t.shutdown = true
	cancel := t.cancel
	activeConn := t.conn
	t.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	t.doneOnce.Do(func() { close(t.done) })
	// Interrupt any socket write stuck under requestMu before waiting for requestMu.
	if activeConn != nil {
		if raw := activeConn.UnderlyingConn(); raw != nil {
			_ = raw.SetWriteDeadline(time.Now())
		}
	}

	// Cancellation above must happen before waiting on Start that may be dialing or handshaking,
	// or a synthesis stuck in a socket write.
	t.requestMu.Lock()
	defer t.requestMu.Unlock()

	t.mu.Lock()
	conn := t.conn
	ended := t.readDone
	pending := len(t.order)
	t.mu.Unlock()

	sendWait := min(t.options.DrainTimeout, closeSendWait)
	readerStopped := ended == nil
	if conn != nil {
		if pending > 0 {
			select {
			case <-t.drained:
			case <-ended:
				readerStopped = true
			case <-time.After(t.options.DrainTimeout):
				t.logger.Debug("timed out waiting for audio in flight")
			}
		}
		if raw := conn.UnderlyingConn(); raw != nil {
			_ = raw.SetWriteDeadline(time.Now().Add(sendWait))
		}
		// A dead connection must not stop teardown, so the close frame is best effort.
		if err := t.writeFrame(controlFrame{Type: controlClose}); err != nil {
			t.logger.Debug("close frame not delivered", "error", err)
		}
		t.mu.Lock()
		if t.conn == conn {
			t.conn = nil
		}
		t.mu.Unlock()
		// Best effort during session teardown.
		_ = conn.Close()
	}

	if ended != nil && !readerStopped {
		select {
		case <-ended:
		case <-time.After(t.options.DrainTimeout):
			t.logger.Debug("timed out waiting for reader to exit")
		}
	}

	// Whatever the deployment never finalled is still work the caller asked for, so it is
	// settled as interrupted rather than left unaccounted for. Flushed utterances share one
	// deadline to wait for SynthesisStarted; unflushed partials settle directly (matching
	// Interrupt).
	deadline := time.Now().Add(sendWait)
	for _, item := range t.takeRemaining() {
		if item.flushed && !item.utterance.waitAnnouncedWithin(time.Until(deadline)) {
			t.logger.Debug("skipped unannounced utterance on close", "synthesis_id", item.utterance.tracker.ID)
			continue
		}
		_ = t.emitter.SendWithin(item.utterance.tracker.Complete(ProviderName, t.options.Model, true), time.Until(deadline))
	}

	_ = t.emitter.SendWithin(tts.Disconnected{
		Provider: ProviderName,
		Model:    t.options.Model,
		Clean:    true,
		At:       time.Now(),
	}, sendWait)
	t.emitter.Close()
	return nil
}

// Provider implements tts.TTS.
func (t *TTS) Provider() string { return ProviderName }

// Model implements tts.TTS.
func (t *TTS) Model() string { return t.options.Model }

// Voice is the session's voice, or empty when the server picks one.
func (t *TTS) Voice() string { return t.options.Voice }

// Streaming reports true: the deployment accumulates deltas and generates on flush.
func (t *TTS) Streaming() bool { return true }

// Performs reports true: acting a vocal event is what this model is chosen for.
func (t *TTS) Performs() bool { return true }

// Prompt tells the model writing the lines which events this voice acts.
func (t *TTS) Prompt() string { return VocalEventPrompt }

// SampleRate is the rate the audio comes back at.
func (t *TTS) SampleRate() int { return t.options.SampleRate }

// Client exposes the underlying WebSocket so callers can use the deployment directly.
func (t *TTS) Client() *websocket.Conn {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.conn
}

// handshake sends the audio metadata and waits for the server to acknowledge it.
func (t *TTS) handshake(ctx context.Context, conn *websocket.Conn) error {
	payload, err := json.Marshal(clientMetadata{SampleRate: t.options.SampleRate, Encoding: "linear16"})
	if err != nil {
		return stack.Wrap(fmt.Errorf("breeze: encode metadata: %w", err))
	}
	aborted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(aborted)
		// Unblock an in-flight handshake read or write when ctx or Close cancels.
		_ = conn.Close()
	})
	var disarmOnce sync.Once
	canceled := false
	disarm := func() bool {
		disarmOnce.Do(func() {
			if !stop() {
				<-aborted
				canceled = true
			}
		})
		return canceled
	}
	defer disarm()

	if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		if ctx.Err() != nil {
			return stack.Wrap(fmt.Errorf("breeze: send metadata: %w", ctx.Err()))
		}
		return stack.Wrap(fmt.Errorf("breeze: send metadata: %w", err))
	}

	_, raw, err := conn.ReadMessage()
	if err != nil {
		if ctx.Err() != nil {
			return stack.Wrap(fmt.Errorf("breeze: read handshake: %w", ctx.Err()))
		}
		return stack.Wrap(fmt.Errorf("breeze: read handshake: %w", err))
	}

	var message serverMessage
	if err := json.Unmarshal(raw, &message); err != nil {
		return stack.Wrap(fmt.Errorf("breeze: decode handshake: %w", err))
	}
	if message.Type == messageError {
		return stack.Wrap(fmt.Errorf("breeze: handshake rejected: %s", message.Error))
	}
	if message.Type != messageReady {
		return stack.Wrap(fmt.Errorf("breeze: expected %q, got %q", messageReady, message.Type))
	}
	if message.SampleRate != 0 && message.SampleRate != t.options.SampleRate {
		return stack.Wrap(fmt.Errorf(
			"breeze: deployment generates at %d Hz, session wants %d",
			message.SampleRate, t.options.SampleRate,
		))
	}
	// Disarm cancellation before returning nil so AfterFunc cannot close conn after Start installs it.
	if disarm() || ctx.Err() != nil {
		err := ctx.Err()
		if err == nil {
			err = context.Canceled
		}
		return stack.Wrap(fmt.Errorf("breeze: read handshake: %w", err))
	}
	return nil
}

// track returns the tracker for a request's utterance, creating it on first sight.
func (t *TTS) track(request tts.Request) (*utterance, bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.shutdown {
		return nil, false, stack.Wrap(errors.New("breeze: session closed"))
	}
	if !t.started || t.conn == nil {
		return nil, false, stack.Wrap(errors.New("breeze: not started"))
	}
	// A partial with no id could not be matched to its continuation, so it is a caller
	// error rather than something to silently drop.
	if !request.Final && request.ID == "" {
		return nil, false, stack.Wrap(errors.New("breeze: a partial request needs an id"))
	}

	current := t.speaking[request.ID]
	opened := current == nil
	if opened {
		current = &utterance{tracker: tts.NewSynthesis(request.ID), announced: make(chan struct{})}
		t.speaking[current.tracker.ID] = current
	}
	return current, opened, nil
}

// flush moves an utterance into the queue that incoming audio is attributed to.
func (t *TTS) flush(current *utterance) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if current.flushed {
		return true
	}
	current.flushed = true
	t.order = append(t.order, current.tracker.ID)
	return false
}

// forget drops an utterance that never made it to the deployment.
func (t *TTS) forget(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	delete(t.speaking, id)
	for i, queued := range t.order {
		if queued == id {
			t.order = append(t.order[:i], t.order[i+1:]...)
			break
		}
	}
	if len(t.order) == 0 && t.shutdown {
		t.drainedOnce.Do(func() { close(t.drained) })
	}
}

func (t *TTS) flushFrame(id string, request tts.Request) controlFrame {
	return controlFrame{
		Type:           controlFlush,
		ID:             id,
		Instruction:    t.voiceFor(request),
		ReferenceAudio: t.options.ReferenceAudio,
		ReferenceText:  t.options.ReferenceText,
	}
}

// voiceFor lets a request override the session's voice, which the deployment allows
// because the voice is chosen per flush.
func (t *TTS) voiceFor(request tts.Request) string {
	if request.Voice != "" {
		return request.Voice
	}
	return t.options.Voice
}

func (t *TTS) writeFrame(frame controlFrame) error {
	payload, err := json.Marshal(frame)
	if err != nil {
		return stack.Wrap(err)
	}
	return t.write(websocket.TextMessage, payload)
}

func (t *TTS) write(messageType int, payload []byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()

	t.mu.Lock()
	conn := t.conn
	t.mu.Unlock()
	if conn == nil {
		return stack.Wrap(errors.New("not connected"))
	}
	err := conn.WriteMessage(messageType, payload)
	if err != nil {
		t.mu.Lock()
		// Our own Close is no failure.
		if !t.shutdown {
			t.failure = tts.WriteFailure(ProviderName, t.options.Model, err)
		}
		t.mu.Unlock()
	}
	return stack.Wrap(err)
}

// readLoop turns server frames into events until the connection ends.
func (t *TTS) readLoop(conn *websocket.Conn) {
	for {
		messageType, raw, err := conn.ReadMessage()
		if err != nil {
			t.mu.Lock()
			if t.conn == conn {
				t.conn = nil
			}
			closed := t.shutdown
			if t.failure == nil && !closed {
				t.failure = tts.ReadFailure(ProviderName, t.options.Model, err)
			}
			remaining := t.takeRemainingLocked()
			t.mu.Unlock()

			// A dropped socket will send no further audio, so wake Close if it is waiting
			// for the tail to drain.
			t.drainedOnce.Do(func() { close(t.drained) })
			if !closed {
				t.handleReadError(err)
			}
			for _, item := range remaining {
				if item.flushed && !item.utterance.waitAnnounced(t.done) {
					continue
				}
				t.emitter.Send(item.utterance.tracker.Complete(ProviderName, t.options.Model, true))
			}
			return
		}

		if messageType == websocket.BinaryMessage {
			t.handleAudio(raw)
			continue
		}

		var message serverMessage
		if err := json.Unmarshal(raw, &message); err != nil {
			t.logger.Debug("undecodable frame", "error", err, "payload", string(raw))
			continue
		}
		t.handleMessage(message)
	}
}

func (t *TTS) handleReadError(err error) {
	t.mu.Lock()
	closed := t.shutdown
	t.mu.Unlock()
	if closed {
		return
	}

	lost := tts.ReadFailure(ProviderName, t.options.Model, err)
	if lost == nil {
		t.emitter.Send(tts.Disconnected{
			Provider: ProviderName,
			Model:    t.options.Model,
			Clean:    true,
			At:       time.Now(),
		})
		return
	}
	t.emitter.Send(*lost)
}

// handleAudio attributes a binary frame to the oldest utterance in flight. The deployment
// generates one utterance at a time in flush order, so the head of the queue owns it.
func (t *TTS) handleAudio(raw []byte) {
	t.mu.Lock()
	var current *utterance
	if len(t.order) > 0 {
		current = t.speaking[t.order[0]]
	}
	t.mu.Unlock()

	if current == nil {
		t.logger.Debug("audio arrived with nothing in flight", "bytes", len(raw))
		return
	}
	if !current.waitAnnounced(t.done) {
		return
	}
	t.emitter.Send(current.tracker.Chunk(audio.FromBytes(raw, t.options.SampleRate, 1)))
}

func (t *TTS) handleMessage(message serverMessage) {
	switch message.Type {
	case messageFinal:
		t.complete(message, nil)
	case messageError:
		failure := tts.Error{
			Provider:    ProviderName,
			Model:       t.options.Model,
			SynthesisID: message.ID,
			Err:         providerfailure.Wrap(errors.New(message.Error)),
			Context:     "server",
			Fatal:       message.ID == "",
		}
		t.emitter.Send(failure)
		if message.ID != "" {
			t.complete(serverMessage{ID: message.ID, Cancelled: true}, &failure)
		}
	default:
		t.logger.Debug("unhandled frame", "type", message.Type)
	}
}

// takeRemaining removes and returns every utterance the deployment has not finalled.
func (t *TTS) takeRemaining() []remainingUtterance {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.takeRemainingLocked()
}

func (t *TTS) takeRemainingLocked() []remainingUtterance {
	remaining := make([]remainingUtterance, 0, len(t.speaking))
	for _, current := range t.speaking {
		current.tracker.Fail(t.failure)
		remaining = append(remaining, remainingUtterance{utterance: current, flushed: current.flushed})
	}
	clear(t.speaking)
	t.order = nil
	return remaining
}

// complete settles an utterance and signals Close once nothing is left in flight. failure is the
// error that ended it, nil when none did.
func (t *TTS) complete(message serverMessage, failure *tts.Error) {
	t.mu.Lock()
	current := t.speaking[message.ID]
	delete(t.speaking, message.ID)
	for i, queued := range t.order {
		if queued == message.ID {
			t.order = append(t.order[:i], t.order[i+1:]...)
			break
		}
	}
	remaining := len(t.order)
	shutdown := t.shutdown
	t.mu.Unlock()

	if current != nil && current.waitAnnounced(t.done) {
		current.tracker.Fail(failure)
		t.emitter.Send(current.tracker.Complete(ProviderName, t.options.Model, message.Cancelled))
	}
	if remaining == 0 && shutdown {
		t.drainedOnce.Do(func() { close(t.drained) })
	}
}
