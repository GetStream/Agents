// Package inworld implements the tts.TTS contract against Inworld's bidirectional
// WebSocket.
//
// One utterance is one server-side context, which maps onto tts.Request.ID: create opens
// it, send_text streams the words, flush_context ends the text so the tail generates, and
// close_context is barge-in. Audio arrives base64-encoded PCM as it is generated. Frames
// for a context that has already been closed keep draining onto the shared socket, so they
// are dropped rather than spoken over the next sentence.
package inworld

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// ProviderName is the stable name used in routing config and stats.
const ProviderName = "inworld"

// DefaultModel is Realtime TTS-2 Flash, the low-latency member of the TTS-2 family.
const DefaultModel = "inworld-tts-2-flash"

// DefaultVoiceID is Sarah, Inworld's own default and the voice the Python plugin uses
// when nobody has picked one.
const DefaultVoiceID = "Sarah"

// DefaultSampleRate matches the other providers: the highest rate the raw PCM output
// offers without paying for bandwidth nobody hears.
const DefaultSampleRate = 24_000

// defaultBaseURL is the production host. The path is appended in url().
const defaultBaseURL = "wss://api.inworld.ai"

// streamPath is the bidirectional socket the Python plugin already speaks.
const streamPath = "/tts/v1/voice:streamBidirectional"

// reconnectDelay is how long to wait before replacing a socket that has closed.
const reconnectDelay = time.Second

// keepAlivePeriod is how often a ping is sent so an idle call does not lose its voice.
const keepAlivePeriod = 30 * time.Second

// maxCancelledIDs bounds recently interrupted context IDs remembered so late server
// status errors replying to close_context frames on already-closed contexts are ignored.
const maxCancelledIDs = 64

// codePermissionDenied is gRPC's PERMISSION_DENIED, the code of a frame that refuses the key.
const codePermissionDenied = 7

// Options configures the provider. APIKey falls back to INWORLD_API_KEY and VoiceID to
// INWORLD_VOICE_ID.
type Options struct {
	APIKey string
	// VoiceID is the speaker used for utterances that do not name one of their own.
	VoiceID string
	Model   string
	// SampleRate is the rate to synthesise at.
	SampleRate int
	// DeliveryMode is how much the voice may vary between chunks: STABLE, BALANCED or
	// CREATIVE. It is what this family has instead of a temperature, which the TTS-2
	// models ignore. Empty leaves it to the server.
	DeliveryMode string
	// BaseURL overrides the host, for a proxy or a test server.
	BaseURL string
	// HandshakeTimeout bounds the initial connect.
	HandshakeTimeout time.Duration
	Logger           *slog.Logger

	// reconnect is how long to wait before replacing a socket that closed. Unexported
	// because it exists so a test need not wait out the real one.
	reconnect time.Duration
}

// createConfig is the body of the frame that opens a context.
type createConfig struct {
	VoiceID       string      `json:"voiceId"`
	ModelID       string      `json:"modelId"`
	AudioConfig   audioConfig `json:"audioConfig"`
	Temperature   float64     `json:"temperature"`
	DeliveryMode  string      `json:"deliveryMode,omitempty"`
	AutoMode      bool        `json:"autoMode"`
	TimestampType string      `json:"timestampType"`
}

type audioConfig struct {
	AudioEncoding   string `json:"audioEncoding"`
	SampleRateHertz int    `json:"sampleRateHertz"`
	// BitRate is for MP3 alone, which only a recording asks for.
	BitRate int `json:"bitRate,omitempty"`
}

type sendText struct {
	Text string `json:"text"`
}

// emptyAction is a JSON object with no fields. Inworld's flush_context and close_context
// are that shape, and encoding/json omits an empty map under omitempty, so a pointer to
// an empty struct is what actually appears on the wire.
type emptyAction struct{}

// clientFrame is one message sent upstream. Only one of the action fields is set.
type clientFrame struct {
	ContextID    string        `json:"contextId"`
	Create       *createConfig `json:"create,omitempty"`
	SendText     *sendText     `json:"send_text,omitempty"`
	FlushContext *emptyAction  `json:"flush_context,omitempty"`
	CloseContext *emptyAction  `json:"close_context,omitempty"`
}

// serverFrame is a message from Inworld. Audio and control live under result; a top-level
// error is a session-wide failure.
type serverFrame struct {
	Result *serverResult `json:"result"`
	Error  any           `json:"error"`
}

type serverResult struct {
	ContextID      string          `json:"contextId"`
	AudioChunk     *serverAudio    `json:"audioChunk"`
	FlushCompleted json.RawMessage `json:"flushCompleted"`
	ContextClosed  json.RawMessage `json:"contextClosed"`
	Status         *serverStatus   `json:"status"`
}

type serverAudio struct {
	AudioContent string `json:"audioContent"`
}

type serverStatus struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// closeSendWait bounds event delivery during Close so a consumer that stopped reading
// cannot deadlock teardown before emitter.Close cancels blocked sends.
const closeSendWait = 250 * time.Millisecond

// connState tracks the lifecycle of the provider's WebSocket session.
type connState uint8

const (
	connUnstarted connState = iota
	connConnecting
	connConnected
	connDisconnected
	connShutdown
)

// utteranceState tracks one synthesis from creation through audio drain or barge-in.
type utteranceState uint8

const (
	utteranceActive utteranceState = iota
	// utteranceDraining means FlushCompleted has settled accounting, while the server may
	// still be sending this context's tail audio until ContextClosed arrives.
	utteranceDraining
	// utteranceInterrupted means barge-in ended the utterance and any remaining audio on
	// the wire must be dropped.
	utteranceInterrupted
)

// utterance is one synthesis in flight.
type utterance struct {
	tracker *tts.Synthesis
	voice   string
	conn    *websocket.Conn
	// announced closes once SynthesisStarted has been emitted so AudioChunk and
	// SynthesisComplete cannot overtake it on a concurrent response or disconnect.
	announced chan struct{}
	once      sync.Once
	state     utteranceState
	// closed means close_context has already gone out. A second one provokes an error
	// frame that derails the next utterance.
	closed bool
	// refusal is the error with which the server refused the key of conn, nil when it did not.
	refusal *tts.Error
}

func (u *utterance) announce() {
	if u.announced != nil {
		u.once.Do(func() { close(u.announced) })
	}
}

// waitAnnounced waits until SynthesisStarted has been emitted for this utterance.
func (u *utterance) waitAnnounced(done <-chan struct{}) {
	if u.announced == nil {
		return
	}
	select {
	case <-u.announced:
	case <-done:
	}
}

// waitAnnouncedWithin waits up to wait for SynthesisStarted to be emitted so Close does
// not deliver SynthesisComplete ahead of a racing Synthesize while remaining bounded when
// the consumer stopped draining Events.
func (u *utterance) waitAnnouncedWithin(wait time.Duration) bool {
	if u.announced == nil {
		return true
	}
	select {
	case <-u.announced:
		return true
	default:
	}
	if wait <= 0 {
		return false
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-u.announced:
		return true
	case <-timer.C:
		return false
	}
}

// TTS is a streaming Inworld text-to-speech session.
type TTS struct {
	// call is the context of the call that Start got. The goroutines of the session start
	// under it, also after a redial.
	call    context.Context
	options Options
	keys    *keypool.Pool
	logger  *slog.Logger
	emitter *tts.Emitter

	conn     *websocket.Conn
	readDone chan struct{}
	// requestMu serialises Start, Synthesize, Interrupt and Close so barge-in cannot race
	// with a concurrent synthesis. Always acquired before writeMu and mu.
	requestMu sync.Mutex
	// writeMu serialises writes and dials: a websocket connection allows only one writer,
	// and serialising dials keeps background redial from racing with on-demand reconnect.
	// Always acquired before mu.
	writeMu sync.Mutex

	// done stops a reconnect that is waiting, so a socket is not reopened behind Close.
	done     chan struct{}
	doneOnce sync.Once
	// ctx is Start's, without its cancellation: a reconnect is traced under the session that
	// started the voice, and cancel aborts an in-flight dial when Close runs.
	ctx    context.Context
	cancel context.CancelFunc

	mu sync.Mutex
	// active holds utterances currently being spoken. Once FlushCompleted settles
	// accounting, an utterance moves to draining so tail audio is still forwarded while a
	// reused ID can open a fresh entry in active without ContextClosed clobbering it.
	active         map[string]*utterance
	draining       map[string]*utterance
	cancelled      map[string]struct{}
	cancelledOrder []string
	state          connState
	// refusal is the error with which the server refused the key of conn, nil when it did not. An
	// utterance keeps the refusal of its own connection after conn is replaced.
	refusal *tts.Error
}

// New validates the options and returns an unstarted provider.
func New(options Options) (*TTS, error) {
	keys := keypool.FromEnv(options.APIKey, "INWORLD_API_KEY").Pin()
	if keys.Len() == 0 {
		return nil, stack.Wrap(errors.New("inworld: api key is required (set INWORLD_API_KEY)"))
	}
	options.APIKey = keys.Peek()
	if options.VoiceID == "" {
		options.VoiceID = os.Getenv("INWORLD_VOICE_ID")
	}
	if options.VoiceID == "" {
		options.VoiceID = DefaultVoiceID
	}
	if options.Model == "" {
		options.Model = DefaultModel
	}
	if options.SampleRate == 0 {
		options.SampleRate = DefaultSampleRate
	}
	if options.SampleRate <= 0 {
		return nil, stack.Wrap(fmt.Errorf("inworld: sample rate must be positive, got %d", options.SampleRate))
	}
	if options.BaseURL == "" {
		options.BaseURL = defaultBaseURL
	}
	if options.HandshakeTimeout == 0 {
		options.HandshakeTimeout = 15 * time.Second
	}
	if options.reconnect == 0 {
		options.reconnect = reconnectDelay
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &TTS{
		options:   options,
		keys:      keys,
		logger:    logger.With("provider", ProviderName, "model", options.Model),
		emitter:   tts.NewEmitter(64),
		active:    map[string]*utterance{},
		draining:  map[string]*utterance{},
		cancelled: map[string]struct{}{},
		done:      make(chan struct{}),
	}, nil
}

// Start dials the WebSocket. There is no handshake to wait for: the connection is ready
// for a create frame as soon as it is open.
func (t *TTS) Start(ctx context.Context) error {
	t.requestMu.Lock()
	t.writeMu.Lock()

	t.mu.Lock()
	if t.state == connShutdown {
		t.mu.Unlock()
		t.writeMu.Unlock()
		t.requestMu.Unlock()
		return stack.Wrap(errors.New("inworld: session closed"))
	}
	if t.state != connUnstarted {
		t.mu.Unlock()
		t.writeMu.Unlock()
		t.requestMu.Unlock()
		return stack.Wrap(errors.New("inworld: already started"))
	}
	t.state = connConnecting
	session, cancel := context.WithCancel(context.WithoutCancel(ctx))
	t.ctx = session
	t.cancel = cancel
	t.call = ctx
	t.mu.Unlock()

	dialCtx, cancelDial := context.WithCancel(ctx)
	stopSession := context.AfterFunc(session, cancelDial)
	err := t.dialLocked(dialCtx, connUnstarted)
	stopSession()
	cancelDial()
	if err != nil {
		t.mu.Lock()
		t.ctx = nil
		t.cancel = nil
		t.mu.Unlock()
		cancel()
		t.writeMu.Unlock()
		t.requestMu.Unlock()
		return err
	}

	t.mu.Lock()
	shutdown := t.state == connShutdown
	t.mu.Unlock()
	t.writeMu.Unlock()
	t.requestMu.Unlock()
	if shutdown {
		return stack.Wrap(errors.New("inworld: session closed"))
	}

	t.emitter.Send(tts.Connected{Provider: ProviderName, Model: t.options.Model, At: time.Now()})
	goroutine.Go(ctx, t.keepAlive)
	return nil
}

// dialLocked opens a connection and installs it as the active socket. Callers must hold
// writeMu so concurrent redials cannot race and leak a live socket. On dial failure the
// connection transitions to failState (connUnstarted for initial Start, connDisconnected
// for subsequent reconnects).
func (t *TTS) dialLocked(ctx context.Context, failState connState) error {
	t.mu.Lock()
	if t.state == connShutdown {
		t.mu.Unlock()
		return stack.Wrap(errors.New("inworld: closed"))
	}
	if t.state == connConnected && t.conn != nil {
		t.mu.Unlock()
		return nil
	}
	t.state = connConnecting
	t.mu.Unlock()

	dialer := &websocket.Dialer{HandshakeTimeout: t.options.HandshakeTimeout}
	conn, response, _, err := t.keys.Dial(ctx, dialer, func(key string) (string, http.Header) {
		return t.url(), http.Header{
			"Authorization": []string{"Basic " + key},
			"X-Request-Id":  []string{uuid.NewString()},
		}
	})
	if err != nil {
		t.mu.Lock()
		if t.state == connConnecting {
			t.state = failState
		}
		t.mu.Unlock()
		if response != nil {
			return stack.Wrap(fmt.Errorf("inworld: dial: %w (http %d)", err, response.StatusCode))
		}
		return stack.Wrap(fmt.Errorf("inworld: dial: %w", err))
	}

	t.mu.Lock()
	if t.state == connShutdown {
		t.mu.Unlock()
		// Close arrived while dialing.
		_ = conn.Close()
		return stack.Wrap(errors.New("inworld: closed"))
	}
	ended := make(chan struct{})
	t.conn = conn
	t.refusal = nil
	t.readDone = ended
	t.state = connConnected
	t.mu.Unlock()

	goroutine.Go(t.call, func() {
		defer close(ended)
		t.readLoop(conn)
	})
	return nil
}

func (t *TTS) redial() {
	select {
	case <-t.done:
		return
	case <-time.After(t.options.reconnect):
	}

	t.writeMu.Lock()

	t.mu.Lock()
	if t.state != connDisconnected {
		t.mu.Unlock()
		t.writeMu.Unlock()
		return
	}
	t.mu.Unlock()

	if err := t.dialLocked(t.ctx, connDisconnected); err != nil {
		t.writeMu.Unlock()
		t.logger.Debug("could not reopen the voice, leaving it to the next utterance",
			"error", err)
		return
	}
	t.writeMu.Unlock()

	t.logger.Info("reopened the voice after an idle hang-up")
	t.emitter.Send(tts.Connected{Provider: ProviderName, Model: t.options.Model, At: time.Now()})
}

// Synthesize sends text upstream. Several requests sharing an ID stream one utterance, and
// the one with Final set flushes the context so the tail of the audio is generated at once.
func (t *TTS) Synthesize(request tts.Request) error {
	t.requestMu.Lock()

	current, opened, err := t.utteranceFor(request)
	if err != nil {
		t.requestMu.Unlock()
		return err
	}

	var abandoned []*utterance
	if opened {
		abandoned, err = t.sendCreate(current, clientFrame{
			ContextID: current.tracker.ID,
			Create: &createConfig{
				VoiceID: current.voice,
				ModelID: t.options.Model,
				AudioConfig: audioConfig{
					AudioEncoding:   "PCM",
					SampleRateHertz: t.options.SampleRate,
				},
				Temperature:  1.1,
				DeliveryMode: t.options.DeliveryMode,
				// The agent already flushes at sentence boundaries. Letting the server
				// decide as well splits a streamed utterance into several billed ones.
				AutoMode:      false,
				TimestampType: "TIMESTAMP_TYPE_UNSPECIFIED",
			},
		})
		if err != nil {
			t.forget(current.tracker.ID, current)
			current.announce()
			t.requestMu.Unlock()
			t.emitInterrupted(abandoned, nil)
			return stack.Wrap(fmt.Errorf("inworld: create context: %w", err))
		}
	}

	var retErr error
	if request.Text != "" || request.Final {
		t.mu.Lock()
		targetConn := current.conn
		t.mu.Unlock()

		if request.Text != "" {
			current.tracker.AddText(request.Text)
			// The text is not taken until all of it is sent, since a failed write can end the utterance.
			current.tracker.Uncount(-utf8.RuneCountInString(request.Text))
			// Continuations belong to the socket where the context was created; redialing a new
			// socket without Create would send an unknown context ID and orphan sibling utterances.
			if err := t.sendOn(targetConn, clientFrame{
				ContextID: current.tracker.ID,
				SendText:  &sendText{Text: request.Text},
			}); err != nil {
				if opened {
					t.forget(current.tracker.ID, current)
					current.announce()
				}
				retErr = stack.Wrap(fmt.Errorf("inworld: send text: %w", err))
			}
		}

		if retErr == nil && request.Final {
			if err := t.sendOn(targetConn, clientFrame{
				ContextID:    current.tracker.ID,
				FlushContext: &emptyAction{},
			}); err != nil {
				if opened {
					t.forget(current.tracker.ID, current)
					current.announce()
				}
				retErr = stack.Wrap(fmt.Errorf("inworld: flush: %w", err))
			}
		}
		if retErr == nil {
			current.tracker.Uncount(utf8.RuneCountInString(request.Text))
		}
	}
	t.requestMu.Unlock()

	t.emitInterrupted(abandoned, nil)
	if retErr != nil {
		return retErr
	}
	// Emit after releasing requestMu so Close cannot deadlock on requestMu if the
	// consumer stopped draining a full Events buffer.
	if opened {
		t.emitter.Send(tts.SynthesisStarted{
			SynthesisID: current.tracker.ID,
			Provider:    ProviderName,
			Model:       t.options.Model,
			Voice:       current.voice,
			At:          time.Now(),
		})
		current.announce()
	}
	return nil
}

// Interrupt closes every context in flight, which stops the server generating and stops
// audio already on the wire from being forwarded.
func (t *TTS) Interrupt() error {
	t.requestMu.Lock()

	t.mu.Lock()
	interrupting := make([]*utterance, 0, len(t.active))
	for id, current := range t.active {
		if current.state == utteranceActive {
			current.state = utteranceInterrupted
			t.markCancelledLocked(id)
			interrupting = append(interrupting, current)
		}
	}
	for id, current := range t.draining {
		// Already settled for accounting; drop any remaining tail.
		current.state = utteranceInterrupted
		t.markCancelledLocked(id)
		delete(t.draining, id)
	}
	t.mu.Unlock()

	var failures []error
	settled := make([]*utterance, 0, len(interrupting))
	for _, current := range interrupting {
		if err := t.closeContext(current); err != nil {
			failures = append(failures, err)
		}
		t.mu.Lock()
		if t.active[current.tracker.ID] == current {
			delete(t.active, current.tracker.ID)
			current.tracker.Fail(current.refusal)
			settled = append(settled, current)
		}
		t.mu.Unlock()
	}
	t.requestMu.Unlock()

	for _, current := range settled {
		current.waitAnnounced(t.done)
		t.emitter.Send(current.tracker.Complete(ProviderName, t.options.Model, true))
	}

	if len(failures) > 0 {
		return stack.Wrap(fmt.Errorf("inworld: interrupt: %w", errors.Join(failures...)))
	}
	return nil
}

// Events returns audio and synthesis boundaries.
func (t *TTS) Events() <-chan tts.Event { return t.emitter.Events() }

// Close tears down the connection. Anything still in flight is reported as interrupted so
// no work goes unaccounted for.
func (t *TTS) Close() error {
	t.mu.Lock()
	if t.state == connShutdown {
		t.mu.Unlock()
		return nil
	}
	t.state = connShutdown
	cancel := t.cancel
	conn := t.conn
	t.conn = nil
	ended := t.readDone
	t.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	t.doneOnce.Do(func() { close(t.done) })

	// Close the active socket before taking requestMu so any stuck WriteMessage under
	// requestMu unblocks immediately.
	if conn != nil {
		deadline := time.Now().Add(closeSendWait)
		message := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")
		if err := conn.WriteControl(websocket.CloseMessage, message, deadline); err != nil {
			t.logger.Debug("close frame not delivered", "error", err)
		}
		// Best effort during session teardown.
		_ = conn.Close()
	}

	// Cancellation and socket close above must happen before waiting on Start, Synthesize
	// or Interrupt that may be dialing or writing.
	t.requestMu.Lock()
	defer t.requestMu.Unlock()

	t.mu.Lock()
	if t.readDone != nil {
		ended = t.readDone
	}
	t.mu.Unlock()

	t.settleOutstandingWithin(closeSendWait)

	if ended != nil {
		select {
		case <-ended:
		case <-time.After(time.Second):
			t.logger.Debug("timed out waiting for reader to exit")
		}
	}

	t.emitter.Close()
	return nil
}

func (t *TTS) Provider() string { return ProviderName }

func (t *TTS) Model() string { return t.options.Model }

// Voice is the voice id used for utterances that do not name one.
func (t *TTS) Voice() string { return t.options.VoiceID }

func (t *TTS) Streaming() bool { return true }

func (t *TTS) Performs() bool { return false }

func (t *TTS) Prompt() string { return "" }

func (t *TTS) SampleRate() int { return t.options.SampleRate }

func (t *TTS) Client() *websocket.Conn {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.conn
}

func (t *TTS) url() string {
	return strings.TrimSuffix(t.options.BaseURL, "/") + streamPath
}

func (t *TTS) utteranceFor(request tts.Request) (*utterance, bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	switch t.state {
	case connShutdown:
		return nil, false, stack.Wrap(errors.New("inworld: session closed"))
	case connUnstarted:
		return nil, false, stack.Wrap(errors.New("inworld: not started"))
	}

	if request.ID != "" {
		if existing, ok := t.active[request.ID]; ok {
			if request.Voice != "" && request.Voice != existing.voice {
				return nil, false, stack.Wrap(fmt.Errorf(
					"inworld: utterance %s is being said in voice %s, not %s",
					request.ID, existing.voice, request.Voice))
			}
			return existing, false, nil
		}
	}

	speaker := request.Voice
	if speaker == "" {
		speaker = t.options.VoiceID
	}
	current := &utterance{
		tracker:   tts.NewSynthesis(request.ID),
		voice:     speaker,
		announced: make(chan struct{}),
		state:     utteranceActive,
	}
	t.clearCancelledLocked(current.tracker.ID)
	t.active[current.tracker.ID] = current
	return current, true, nil
}

// sendCreate writes an opening create frame, reconnecting if the session is disconnected
// or the existing socket fails a write. Sibling utterances bound to a replaced failed socket
// are returned for the caller to settle after releasing writeMu and requestMu, and
// current.conn is assigned under writeMu so handleReadError cannot miss it.
func (t *TTS) sendCreate(current *utterance, message clientFrame) ([]*utterance, error) {
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, stack.Wrap(err)
	}

	t.writeMu.Lock()
	defer t.writeMu.Unlock()

	t.mu.Lock()
	conn, state := t.conn, t.state
	t.mu.Unlock()
	if state == connShutdown || state == connUnstarted {
		return nil, stack.Wrap(errors.New("not connected"))
	}
	var failedConn *websocket.Conn
	if state == connConnected && conn != nil {
		if err := conn.WriteMessage(websocket.TextMessage, payload); err == nil {
			t.bind(current, conn)
			return nil, nil
		}
		// Close the broken socket before replacing it so its read loop exits.
		_ = conn.Close()
		t.mu.Lock()
		if t.conn == conn && t.state != connShutdown {
			t.conn = nil
			t.state = connDisconnected
		}
		t.mu.Unlock()
		failedConn = conn
	}

	t.logger.Debug("reconnecting to speak")
	if err := t.dialLocked(t.ctx, connDisconnected); err != nil {
		return nil, err
	}
	var abandoned []*utterance
	if failedConn != nil {
		abandoned = t.takeConn(failedConn, current)
	}

	t.mu.Lock()
	conn = t.conn
	t.mu.Unlock()
	if conn == nil {
		return abandoned, stack.Wrap(errors.New("not connected"))
	}
	if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		return abandoned, stack.Wrap(err)
	}
	t.bind(current, conn)
	return abandoned, nil
}

// sendOn writes a frame to the current socket only if it matches target, without redialing.
func (t *TTS) sendOn(target *websocket.Conn, message clientFrame) error {
	payload, err := json.Marshal(message)
	if err != nil {
		return stack.Wrap(err)
	}

	t.writeMu.Lock()
	defer t.writeMu.Unlock()

	t.mu.Lock()
	conn, state := t.conn, t.state
	t.mu.Unlock()
	if state != connConnected || conn == nil || (target != nil && conn != target) {
		return stack.Wrap(errors.New("not connected"))
	}
	if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		// Close the broken socket so its read loop reports the disconnect and settles active work.
		_ = conn.Close()
		t.mu.Lock()
		if t.conn == conn && t.state != connShutdown {
			t.conn = nil
			t.state = connDisconnected
		}
		t.mu.Unlock()
		return stack.Wrap(err)
	}
	return nil
}

func (t *TTS) keepAlive() {
	ticker := time.NewTicker(keepAlivePeriod)
	defer ticker.Stop()

	for {
		select {
		case <-t.done:
			return
		case <-ticker.C:
			t.mu.Lock()
			conn := t.conn
			t.mu.Unlock()
			if conn == nil {
				continue
			}
			deadline := time.Now().Add(time.Second)
			if err := conn.WriteControl(websocket.PingMessage, nil, deadline); err != nil {
				t.logger.Debug("keepalive not delivered", "error", err)
			}
		}
	}
}

func (t *TTS) readLoop(conn *websocket.Conn) {
	refused := false
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.handleReadError(conn, err)
			return
		}

		var message serverFrame
		if err := json.Unmarshal(raw, &message); err != nil {
			t.logger.Debug("undecodable frame", "error", err)
			continue
		}
		if refusesKey(message.Error) && !refused {
			refused = true
			t.refuse(conn, message.Error)
			t.keys.InvalidKey(t.call)
		}
		t.handleMessage(message)
	}
}

// refusesKey reports whether a frame's error is the one the server sends, right after
// accepting the handshake, on a key it does not take: gRPC code 7 (PERMISSION_DENIED) with one
// of these texts. Code 7 alone is any permission the key lacks.
func refusesKey(frameError any) bool {
	fields, ok := frameError.(map[string]any)
	if !ok {
		return false
	}
	message, _ := fields["message"].(string)
	return fields["code"] == float64(codePermissionDenied) &&
		(strings.Contains(message, "API key does not exist or was deleted") ||
			strings.Contains(message, "Invalid authorization credentials"))
}

// bind puts the utterance on conn. It also gives the utterance any refusal that conn already has,
// since the server can refuse the key before the utterance is bound.
func (t *TTS) bind(current *utterance, conn *websocket.Conn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	current.conn, current.refusal = conn, t.refusal
}

// refuse records that the server refused the key of conn, so that every utterance on conn, now or
// later, carries the refusal.
func (t *TTS) refuse(conn *websocket.Conn, frameError any) {
	failure := t.frameFailure(frameError)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn == conn {
		t.refusal = &failure
	}
	for _, current := range t.active {
		if current.conn == conn {
			current.refusal = &failure
		}
	}
}

// frameFailure is the failure that an error frame with no context reports.
func (t *TTS) frameFailure(frameError any) tts.Error {
	return tts.Error{
		Provider: ProviderName,
		Model:    t.options.Model,
		Err:      providerfailure.Wrap(fmt.Errorf("inworld: %v", frameError)),
		Context:  "server",
		Fatal:    false,
	}
}

func (t *TTS) handleReadError(conn *websocket.Conn, err error) {
	// Serialize recovery with send: a new utterance must not write its create to
	// the dead socket, or have a concurrent redial replace its new context.
	// Release writeMu before emitting events so a full Events buffer cannot block writers
	// and deadlock Close.
	t.writeMu.Lock()

	t.mu.Lock()
	superseded := t.state == connShutdown || (t.conn != nil && t.conn != conn)
	idle := len(t.active) == 0 && len(t.draining) == 0
	t.mu.Unlock()
	if superseded {
		t.writeMu.Unlock()
		return
	}

	if idle && websocket.IsCloseError(err, websocket.CloseAbnormalClosure) {
		// An EOF between utterances lost no speech. Reconnect before reporting
		// success; an EOF with any context still active remains a real failure.
		_ = conn.Close()
		t.mu.Lock()
		if t.conn == conn && t.state != connShutdown {
			t.conn = nil
			t.state = connDisconnected
		}
		t.mu.Unlock()
		if reconnectErr := t.dialLocked(t.ctx, connDisconnected); reconnectErr == nil {
			t.writeMu.Unlock()
			t.logger.Warn("reopened the voice after an idle connection failure", "error", err)
			t.emitter.Send(tts.Connected{Provider: ProviderName, Model: t.options.Model, At: time.Now()})
			return
		} else {
			err = fmt.Errorf("inworld: reopen after %v: %w", err, reconnectErr)
		}
	}

	t.mu.Lock()
	if t.conn == conn && t.state != connShutdown {
		t.conn = nil
		t.state = connDisconnected
	}
	t.mu.Unlock()
	_ = conn.Close()

	abandoned := t.takeConn(conn, nil)
	t.writeMu.Unlock()

	t.emitInterrupted(abandoned, tts.ReadFailure(ProviderName, t.options.Model, err))

	if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		t.emitter.Send(tts.Disconnected{
			Provider: ProviderName,
			Model:    t.options.Model,
			Clean:    true,
			At:       time.Now(),
		})
		goroutine.Go(t.call, t.redial)
		return
	}
	t.emitter.Send(tts.Error{
		Provider: ProviderName,
		Model:    t.options.Model,
		Err:      providerfailure.Wrap(err),
		Context:  "read",
		Fatal:    true,
	})
}

func (t *TTS) handleMessage(message serverFrame) {
	if message.Error != nil {
		t.emitter.Send(t.frameFailure(message.Error))
		return
	}
	if message.Result == nil {
		return
	}
	result := message.Result

	if result.Status != nil && result.Status.Code != 0 {
		t.handleStatus(result)
		return
	}

	if result.ContextID != "" {
		if _, ok := t.lookup(result.ContextID); !ok && result.AudioChunk != nil {
			// Audio for a context the agent has left behind: one barge-in abandoned, or
			// one the server has already closed. It keeps draining onto the shared socket
			// afterwards, and speaking it would cut into whatever came next.
			return
		}
	}

	if result.AudioChunk != nil && result.AudioChunk.AudioContent != "" {
		t.handleAudio(result)
	}
	if len(result.FlushCompleted) > 0 || len(result.ContextClosed) > 0 {
		if result.ContextID == "" {
			return
		}
		// close_context once: a second one provokes an error frame that derails the
		// next utterance. The server sending contextClosed is the close already done.
		if len(result.ContextClosed) > 0 {
			// If an older flushed utterance is draining under this ID, remove only that
			// draining entry so a newer active utterance reusing the ID is left intact.
			if t.finishDraining(result.ContextID) {
				return
			}
			// Marking it before forgetting it looks redundant, and is not: Interrupt takes
			// the utterance out of the map and closes it without the lock, so a barge-in
			// landing here already holds a pointer that outlives the map entry, and the flag
			// is what stops it sending a second close.
			t.markClosed(result.ContextID)
			t.settleUtterance(result.ContextID, false, nil)
			return
		}
		// A flush says the text is in, not that the audio for it has all been sent. The
		// utterance is reported finished here so a caller is never left waiting on a
		// context the server declines to acknowledge, but it is kept so the rest of its
		// own audio is still spoken rather than dropped as somebody else's.
		t.closeByID(result.ContextID)
		t.complete(result.ContextID)
	}
}

func (t *TTS) handleStatus(result *serverResult) {
	var failure *tts.Error
	if result.ContextID != "" && t.isCancelled(result.ContextID) {
		t.logger.Debug("ignoring server status for cancelled context",
			"context_id", result.ContextID, "code", result.Status.Code, "message", result.Status.Message)
	} else {
		err := errors.New(result.Status.Message)
		if result.Status.Message == "" {
			err = fmt.Errorf("inworld rejected the request (status %d)", result.Status.Code)
		}
		failure = &tts.Error{
			Provider:    ProviderName,
			Model:       t.options.Model,
			SynthesisID: result.ContextID,
			Err:         providerfailure.Wrap(err),
			Context:     "server",
			Fatal:       false,
		}
		t.emitter.Send(*failure)
	}
	if result.ContextID != "" {
		t.settleUtterance(result.ContextID, false, failure)
	}
	if strings.Contains(strings.ToLower(result.Status.Message), "max contexts limit reached") {
		t.resetConnection()
	}
}

func (t *TTS) handleAudio(result *serverResult) {
	raw, err := base64.StdEncoding.DecodeString(result.AudioChunk.AudioContent)
	if err != nil {
		t.emitter.Send(tts.Error{
			Provider:    ProviderName,
			Model:       t.options.Model,
			SynthesisID: result.ContextID,
			Err:         providerfailure.Wrap(fmt.Errorf("decode audio: %w", err)),
			Context:     "audio",
		})
		return
	}

	current, ok := t.lookup(result.ContextID)
	if !ok {
		return
	}
	current.waitAnnounced(t.done)
	t.emitter.Send(current.tracker.Chunk(audio.FromBytes(raw, t.options.SampleRate, 1)))
}

// complete reports an utterance finished, once. A normally flushed utterance moves into
// draining rather than being forgotten: flushing a context only says the text is in, and
// the audio for it goes on arriving afterwards. An interrupted utterance is removed
// immediately because its audio is dropped.
func (t *TTS) complete(id string) {
	t.settleUtterance(id, true, nil)
}

// settleUtterance reports an utterance finished. failure is the error that ended it, nil when none
// did. An utterance that drains carries no failure, since its audio can still come.
func (t *TTS) settleUtterance(id string, drain bool, failure *tts.Error) {
	t.mu.Lock()
	current, ok := t.active[id]
	if !ok {
		t.mu.Unlock()
		return
	}
	interrupted := current.state == utteranceInterrupted
	delete(t.active, id)
	if !interrupted && drain {
		current.state = utteranceDraining
		t.draining[id] = current
	} else {
		current.tracker.Fail(failure)
		current.tracker.Fail(current.refusal)
	}
	t.mu.Unlock()

	current.waitAnnounced(t.done)
	t.emitter.Send(current.tracker.Complete(ProviderName, t.options.Model, interrupted))
}

func (t *TTS) settleOutstandingWithin(wait time.Duration) {
	t.mu.Lock()
	outstanding := make([]*utterance, 0, len(t.active))
	for _, current := range t.active {
		current.tracker.Fail(current.refusal)
		outstanding = append(outstanding, current)
	}
	clear(t.active)
	clear(t.draining)
	t.mu.Unlock()

	deadline := time.Now().Add(wait)
	for _, current := range outstanding {
		if !current.waitAnnouncedWithin(time.Until(deadline)) {
			t.logger.Debug("skipped unannounced utterance on close", "synthesis_id", current.tracker.ID)
			continue
		}
		_ = t.emitter.SendWithin(current.tracker.Complete(ProviderName, t.options.Model, true), time.Until(deadline))
	}
}

// takeConn removes active utterances bound to conn (except exclude) and drops any
// draining utterances from that socket without emitting events.
func (t *TTS) takeConn(conn *websocket.Conn, exclude *utterance) []*utterance {
	t.mu.Lock()
	defer t.mu.Unlock()

	var outstanding []*utterance
	for id, current := range t.active {
		if current == exclude || (conn != nil && current.conn != conn) {
			continue
		}
		delete(t.active, id)
		current.tracker.Fail(current.refusal)
		outstanding = append(outstanding, current)
	}
	for id, current := range t.draining {
		if conn == nil || current.conn == conn {
			delete(t.draining, id)
		}
	}
	return outstanding
}

// emitInterrupted reports utterances that were cut short. failure is nil when the provider did not
// fail, or did not say so yet.
func (t *TTS) emitInterrupted(outstanding []*utterance, failure *tts.Error) {
	for _, current := range outstanding {
		current.waitAnnounced(t.done)
		current.tracker.Fail(failure)
		t.emitter.Send(current.tracker.Complete(ProviderName, t.options.Model, true))
	}
}

func (t *TTS) finishDraining(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	current, ok := t.draining[id]
	if !ok {
		return false
	}
	current.closed = true
	delete(t.draining, id)
	return true
}

func (t *TTS) lookup(id string) (*utterance, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if current, ok := t.active[id]; ok {
		if current.state == utteranceInterrupted {
			return nil, false
		}
		return current, true
	}
	if current, ok := t.draining[id]; ok && current.state != utteranceInterrupted {
		return current, true
	}
	return nil, false
}

func (t *TTS) markCancelledLocked(id string) {
	if id == "" {
		return
	}
	if _, exists := t.cancelled[id]; exists {
		return
	}
	if len(t.cancelledOrder) >= maxCancelledIDs {
		delete(t.cancelled, t.cancelledOrder[0])
		copy(t.cancelledOrder, t.cancelledOrder[1:])
		t.cancelledOrder[len(t.cancelledOrder)-1] = id
	} else {
		t.cancelledOrder = append(t.cancelledOrder, id)
	}
	t.cancelled[id] = struct{}{}
}

func (t *TTS) clearCancelledLocked(id string) {
	if _, exists := t.cancelled[id]; !exists {
		return
	}
	delete(t.cancelled, id)
	t.cancelledOrder = slices.DeleteFunc(t.cancelledOrder, func(existing string) bool { return existing == id })
}

func (t *TTS) isCancelled(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if current, ok := t.active[id]; ok && current.state != utteranceInterrupted {
		return false
	}
	_, ok := t.cancelled[id]
	return ok
}

// forget takes an utterance out of the session for good, once the server has acknowledged
// the close or the utterance failed. When target is non-nil it only deletes if the map
// still points at that utterance, avoiding clobbering a reused ID.
func (t *TTS) forget(id string, target *utterance) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if target == nil || t.active[id] == target {
		delete(t.active, id)
	}
}

func (t *TTS) markClosed(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if current, ok := t.active[id]; ok {
		current.closed = true
	}
	if current, ok := t.draining[id]; ok {
		current.closed = true
	}
}

func (t *TTS) closeByID(id string) {
	t.mu.Lock()
	current, ok := t.active[id]
	if !ok {
		current, ok = t.draining[id]
	}
	t.mu.Unlock()
	if !ok {
		return
	}
	// Best effort: closing a flushed context must not block or fail on a dropped socket.
	_ = t.closeContext(current)
}

func (t *TTS) closeContext(current *utterance) error {
	t.mu.Lock()
	if current.closed {
		t.mu.Unlock()
		return nil
	}
	current.closed = true
	id := current.tracker.ID
	target := current.conn
	live := t.state == connConnected && t.conn != nil && (target == nil || t.conn == target)
	t.mu.Unlock()

	// If the socket that owned this context is already gone, the server context is gone too;
	// never redial just to send close_context for a dead connection.
	if !live {
		return nil
	}
	return t.sendOn(target, clientFrame{ContextID: id, CloseContext: &emptyAction{}})
}

func (t *TTS) resetConnection() {
	t.writeMu.Lock()

	t.mu.Lock()
	if t.state == connShutdown {
		t.mu.Unlock()
		t.writeMu.Unlock()
		return
	}
	conn := t.conn
	t.conn = nil
	t.state = connDisconnected
	t.mu.Unlock()

	if conn != nil {
		// Best effort: replacing the socket after hitting max contexts.
		_ = conn.Close()
	}
	abandoned := t.takeConn(conn, nil)

	err := t.dialLocked(t.ctx, connDisconnected)
	t.writeMu.Unlock()

	t.emitInterrupted(abandoned, nil)
	if err != nil {
		t.logger.Debug("could not reopen after a context limit", "error", err)
		return
	}
	t.logger.Info("reopened the voice after a context limit")
	t.emitter.Send(tts.Connected{Provider: ProviderName, Model: t.options.Model, At: time.Now()})
}
