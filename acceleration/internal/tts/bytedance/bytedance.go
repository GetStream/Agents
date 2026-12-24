// Package bytedance implements the tts.TTS contract against ByteDance's Seed TTS 3.0
// bidirectional WebSocket.
//
// One socket is one synthesis session: init opens it with the voice from the URL path,
// text events stream words as deltas arrive, flush submits each utterance's batch and close
// ends input. Audio returns base64-encoded PCM as JSON events. A batch carries no id on the
// wire, so utterances are sent one at a time and any others wait their turn.
package bytedance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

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
const ProviderName = "bytedance"

// DefaultModel is the only model this integration targets.
const DefaultModel = "dola-seed-tts-3.0"

// DefaultVoiceID is Sarah 3.0, an English preset voice from the vendor's voice list, so
// the provider works without a voice having been picked.
const DefaultVoiceID = "multi_female_sarah_v3_uranus_bigtts"

// DefaultSampleRate matches the other providers: the highest rate the raw PCM output
// offers without paying for bandwidth nobody hears.
const DefaultSampleRate = 24_000

// defaultBaseURL is the Asia Pacific production endpoint.
const defaultBaseURL = "wss://voice.ap-southeast-1.bytepluses.com"

// streamPath is the bidirectional streaming endpoint, with the voice in one path segment.
const streamPath = "/api/v3/text-to-speech/%s/streaming-input"

// apiKeyEnvVar holds the credentials when Options does not.
const apiKeyEnvVar = "BYTEDANCE_API_KEY"

// voiceEnvVar holds the voice id when Options.VoiceID does not.
const voiceEnvVar = "BYTEDANCE_VOICE_ID"

// closeSendWait bounds event delivery during Close so a consumer that stopped reading
// cannot deadlock teardown before emitter.Close cancels blocked sends.
const closeSendWait = 250 * time.Millisecond

// Client and server event names.
const (
	eventReady     = "ready"
	eventAudio     = "audio"
	eventFinal     = "final"
	eventError     = "error"
	eventAlignment = "alignment"

	controlInit      = "init"
	controlText      = "text"
	controlFlush     = "flush"
	controlInterrupt = "interrupt"
	controlClose     = "close"

	finalFlushed     = "TTS_STREAM_FINAL_REASON_FLUSHED"
	finalClosed      = "TTS_STREAM_FINAL_REASON_CLOSED"
	finalInterrupted = "TTS_STREAM_FINAL_REASON_INTERRUPTED"
)

// supportedSampleRates are the rates the pcm output format accepts.
var supportedSampleRates = []int{8_000, 16_000, 22_050, 24_000, 32_000, 44_100, 48_000}

// AudioTagPrompt is what a model writing for a Seed TTS 3.0 voice is told about directing
// it. The model acts square-bracketed audio tags instead of reading them out.
const AudioTagPrompt = "Your words are spoken by a voice that performs audio tags. " +
	"Write a short English tag in square brackets just before the words it applies to and it " +
	"will be acted rather than read out: [whispering], [laughs], [excited], [sighs], [slow]. " +
	"A tag stays in effect until another one replaces it. Use one where a person would " +
	"naturally have done so, at most once or twice a turn: a reply full of tags sounds like " +
	"a performance rather than a conversation."

// Options configures the provider. APIKey falls back to BYTEDANCE_API_KEY and VoiceID to
// BYTEDANCE_VOICE_ID.
type Options struct {
	APIKey string
	// VoiceID is the speaker in the URL path. One connection is bound to one voice.
	VoiceID string
	Model   string
	// Language is a code such as en or zh. Empty lets the service detect it.
	Language string
	// SampleRate is the rate to synthesise at, one of supportedSampleRates.
	SampleRate int
	// BaseURL overrides the endpoint, for a proxy or a test server.
	BaseURL string
	// HandshakeTimeout bounds the initial connect and waiting for ready.
	HandshakeTimeout time.Duration
	// CloseTimeout bounds how long Close waits for the server to finish closing.
	CloseTimeout time.Duration
	Logger       *slog.Logger
}

// outputFormat asks for raw PCM at the session's rate. PCM carries no bit rate.
type outputFormat struct {
	Format     string `json:"format"`
	SampleRate int    `json:"sample_rate"`
}

// initMessage opens a synthesis session.
type initMessage struct {
	Event          string       `json:"event"`
	SessionID      string       `json:"session_id,omitempty"`
	ModelID        string       `json:"model_id"`
	LanguageCode   string       `json:"language_code,omitempty"`
	OutputFormat   outputFormat `json:"output_format"`
	EnableSubtitle bool         `json:"enable_subtitle"`
}

// textMessage sends one segment of incremental text.
type textMessage struct {
	Event   string `json:"event"`
	Content string `json:"content"`
}

// eventMessage is a client event with no payload: flush, interrupt or close.
type eventMessage struct {
	Event string `json:"event"`
}

// serverMessage is one event from the server. Only the field matching Event is read.
type serverMessage struct {
	Event     string       `json:"event"`
	SessionID string       `json:"session_id"`
	Audio     string       `json:"audio"`
	IsFinal   bool         `json:"is_final"`
	Reason    string       `json:"reason"`
	Error     *serverError `json:"error"`
	Message   string       `json:"message"`
}

type serverError struct {
	Type      string `json:"type"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Param     string `json:"param"`
	RequestID string `json:"request_id"`
}

type connState uint8

const (
	connUnstarted connState = iota
	connConnecting
	connConnected
	connDisconnected
	connShutdown
)

type utteranceState uint8

const (
	utteranceQueued utteranceState = iota
	utteranceActive
	utteranceInterrupted
)

// utterance is one synthesis in flight. Text arriving while another utterance is active
// waits in pending until this one's turn comes.
type utterance struct {
	tracker   *tts.Synthesis
	voice     string
	announced chan struct{}
	once      sync.Once
	state     utteranceState
	pending   strings.Builder
	final     bool
	flushed   bool
}

func (u *utterance) announce() {
	u.once.Do(func() { close(u.announced) })
}

func (u *utterance) waitAnnounced(done <-chan struct{}) {
	select {
	case <-u.announced:
	case <-done:
	}
}

func (u *utterance) waitAnnouncedWithin(wait time.Duration) bool {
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

// TTS is a streaming Seed TTS 3.0 text-to-speech session.
type TTS struct {
	// call is the context Start got. Goroutines of the session start under it.
	call    context.Context
	options Options
	keys    *keypool.Pool
	logger  *slog.Logger
	emitter *tts.Emitter

	// requestMu serialises Start, Synthesize, Interrupt, Close and message handling that
	// changes the active utterance or connection. Always acquired before writeMu and mu.
	requestMu sync.Mutex
	// writeMu serialises writes: a WebSocket allows one writer.
	writeMu sync.Mutex

	mu       sync.Mutex
	conn     *websocket.Conn
	readDone chan struct{}
	state    connState
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	doneOnce sync.Once
	// active is the utterance the next audio belongs to. The server's events carry no
	// utterance id, so only one is active at a time; the rest wait in queue.
	active *utterance
	queue  []*utterance
	byID   map[string]*utterance
	// carry holds an odd trailing byte of PCM between audio events.
	carry []byte
}

// New validates the options and returns an unstarted provider.
func New(options Options) (*TTS, error) {
	keys := keypool.FromEnv(options.APIKey, apiKeyEnvVar).Pin()
	if keys.Len() == 0 {
		return nil, stack.Wrap(errors.New("bytedance: api key is required (set " + apiKeyEnvVar + ")"))
	}
	options.APIKey = keys.Peek()
	if options.VoiceID == "" {
		options.VoiceID = os.Getenv(voiceEnvVar)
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
	if !slices.Contains(supportedSampleRates, options.SampleRate) {
		return nil, stack.Wrap(fmt.Errorf("bytedance: sample rate %d is not one of %v",
			options.SampleRate, supportedSampleRates))
	}
	if options.BaseURL == "" {
		options.BaseURL = defaultBaseURL
	}
	if !strings.HasPrefix(options.BaseURL, "ws://") && !strings.HasPrefix(options.BaseURL, "wss://") {
		return nil, stack.Wrap(fmt.Errorf("bytedance: base url must be ws:// or wss://, got %s", options.BaseURL))
	}
	if options.HandshakeTimeout == 0 {
		options.HandshakeTimeout = 15 * time.Second
	}
	if options.CloseTimeout == 0 {
		options.CloseTimeout = 2 * time.Second
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &TTS{
		options: options,
		keys:    keys,
		logger:  logger.With("provider", ProviderName, "model", options.Model),
		emitter: tts.NewEmitter(64),
		done:    make(chan struct{}),
		byID:    map[string]*utterance{},
	}, nil
}

// Start dials the WebSocket and sends init, returning once the server reports ready.
func (t *TTS) Start(ctx context.Context) error {
	t.requestMu.Lock()

	t.mu.Lock()
	if t.state == connShutdown {
		t.mu.Unlock()
		t.requestMu.Unlock()
		return stack.Wrap(errors.New("bytedance: session closed"))
	}
	if t.state != connUnstarted {
		t.mu.Unlock()
		t.requestMu.Unlock()
		return stack.Wrap(errors.New("bytedance: already started"))
	}
	t.state = connConnecting
	t.call = ctx
	session, cancel := context.WithCancel(context.WithoutCancel(ctx))
	t.ctx, t.cancel = session, cancel
	t.mu.Unlock()

	dialCtx, cancelDial := context.WithCancel(ctx)
	stop := context.AfterFunc(session, cancelDial)
	err := t.dialAndInitLocked(dialCtx, connUnstarted)
	stop()
	cancelDial()
	if err != nil {
		t.mu.Lock()
		t.ctx = nil
		t.cancel = nil
		if t.state == connConnecting {
			t.state = connUnstarted
		}
		t.mu.Unlock()
		cancel()
		t.requestMu.Unlock()
		return err
	}

	t.mu.Lock()
	shutdown := t.state == connShutdown
	t.mu.Unlock()
	t.requestMu.Unlock()
	if shutdown {
		return stack.Wrap(errors.New("bytedance: session closed"))
	}

	t.emitter.Send(tts.Connected{Provider: ProviderName, Model: t.options.Model, At: time.Now()})
	return nil
}

// dialAndInitLocked opens a socket and completes the init/ready handshake. Callers hold
// requestMu. On failure the state becomes failState.
func (t *TTS) dialAndInitLocked(ctx context.Context, failState connState) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()

	t.mu.Lock()
	if t.state == connShutdown {
		t.mu.Unlock()
		return stack.Wrap(errors.New("bytedance: closed"))
	}
	t.state = connConnecting
	t.mu.Unlock()

	dialer := &websocket.Dialer{HandshakeTimeout: t.options.HandshakeTimeout}
	conn, response, _, err := t.keys.Dial(ctx, dialer, func(key string) (string, http.Header) {
		return t.url(), http.Header{
			"X-Api-Key":    []string{key},
			"X-Request-Id": []string{uuid.NewString()},
		}
	})
	if err != nil {
		t.mu.Lock()
		if t.state == connConnecting {
			t.state = failState
		}
		t.mu.Unlock()
		if response != nil {
			return stack.Wrap(fmt.Errorf("bytedance: dial: %w (http %d)", err, response.StatusCode))
		}
		return stack.Wrap(fmt.Errorf("bytedance: dial: %w", err))
	}

	stop := context.AfterFunc(ctx, func() {
		_ = conn.Close()
	})
	fail := func(err error) error {
		stop()
		_ = conn.Close()
		t.mu.Lock()
		if t.state == connConnecting {
			t.state = failState
		}
		t.mu.Unlock()
		return err
	}

	_ = conn.SetReadDeadline(time.Now().Add(t.options.HandshakeTimeout))
	payload, err := json.Marshal(initMessage{
		Event:          controlInit,
		SessionID:      uuid.NewString(),
		ModelID:        t.options.Model,
		LanguageCode:   t.options.Language,
		OutputFormat:   outputFormat{Format: "pcm", SampleRate: t.options.SampleRate},
		EnableSubtitle: false,
	})
	if err != nil {
		return fail(stack.Wrap(fmt.Errorf("bytedance: encode init: %w", err)))
	}
	if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		if ctx.Err() != nil {
			return fail(stack.Wrap(fmt.Errorf("bytedance: send init: %w", ctx.Err())))
		}
		return fail(stack.Wrap(fmt.Errorf("bytedance: send init: %w", err)))
	}

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			if ctx.Err() != nil {
				return fail(stack.Wrap(fmt.Errorf("bytedance: read ready: %w", ctx.Err())))
			}
			return fail(stack.Wrap(fmt.Errorf("bytedance: read ready: %w", err)))
		}
		var message serverMessage
		if err := json.Unmarshal(raw, &message); err != nil {
			return fail(stack.Wrap(fmt.Errorf("bytedance: decode ready: %w", err)))
		}
		switch message.Event {
		case eventReady:
			if err := conn.SetReadDeadline(time.Time{}); err != nil {
				return fail(stack.Wrap(fmt.Errorf("bytedance: clear read deadline: %w", err)))
			}
			if !stop() || ctx.Err() != nil {
				err := ctx.Err()
				if err == nil {
					err = context.Canceled
				}
				_ = conn.Close()
				t.mu.Lock()
				if t.state == connConnecting {
					t.state = failState
				}
				t.mu.Unlock()
				return stack.Wrap(fmt.Errorf("bytedance: session ended during handshake: %w", err))
			}
			t.mu.Lock()
			if t.state == connShutdown {
				t.mu.Unlock()
				_ = conn.Close()
				return stack.Wrap(errors.New("bytedance: closed"))
			}
			ended := make(chan struct{})
			t.conn = conn
			t.readDone = ended
			t.state = connConnected
			t.carry = nil
			t.mu.Unlock()
			goroutine.Go(t.call, func() {
				defer close(ended)
				t.readLoop(conn)
			})
			return nil
		case eventError:
			return fail(stack.Wrap(fmt.Errorf("bytedance: handshake rejected: %s", describeError(message))))
		default:
			if message.Event == "" && message.Message != "" {
				return fail(stack.Wrap(fmt.Errorf("bytedance: handshake rejected: %s", message.Message)))
			}
			t.logger.Debug("ignoring handshake frame", "event", message.Event)
		}
	}
}

// Synthesize sends text upstream. Several requests sharing an ID stream one utterance, and
// the one with Final set flushes its batch.
func (t *TTS) Synthesize(request tts.Request) error {
	if request.Voice != "" && request.Voice != t.options.VoiceID {
		return stack.Wrap(fmt.Errorf(
			"bytedance: the connection is bound to voice %s, open a new session for %s",
			t.options.VoiceID, request.Voice))
	}
	if !request.Final && request.ID == "" {
		return stack.Wrap(errors.New("bytedance: a partial request needs an id"))
	}
	id := request.ID
	if id == "" {
		id = tts.NewSynthesisID()
	}

	t.requestMu.Lock()

	t.mu.Lock()
	state := t.state
	sessionCtx := t.ctx
	t.mu.Unlock()
	reconnected := false
	switch state {
	case connShutdown:
		t.requestMu.Unlock()
		return stack.Wrap(errors.New("bytedance: session closed"))
	case connUnstarted:
		t.requestMu.Unlock()
		return stack.Wrap(errors.New("bytedance: not started"))
	case connConnecting:
		t.requestMu.Unlock()
		return stack.Wrap(errors.New("bytedance: not connected"))
	case connDisconnected:
		if sessionCtx == nil {
			t.requestMu.Unlock()
			return stack.Wrap(errors.New("bytedance: not started"))
		}
		if err := t.dialAndInitLocked(sessionCtx, connDisconnected); err != nil {
			t.requestMu.Unlock()
			return stack.Wrap(fmt.Errorf("bytedance: reconnect: %w", err))
		}
		reconnected = true
	}

	t.mu.Lock()
	conn := t.conn
	if t.state != connConnected || conn == nil {
		t.mu.Unlock()
		t.requestMu.Unlock()
		return stack.Wrap(errors.New("bytedance: not connected"))
	}
	current := t.byID[id]
	opened := current == nil
	if opened {
		current = &utterance{
			tracker:   tts.NewSynthesis(id),
			voice:     t.options.VoiceID,
			announced: make(chan struct{}),
			state:     utteranceQueued,
		}
		t.byID[id] = current
		if t.active == nil {
			current.state = utteranceActive
			t.active = current
		} else {
			t.queue = append(t.queue, current)
		}
	}
	active := current.state == utteranceActive
	t.mu.Unlock()

	var writeErr error
	if active {
		if request.Text != "" {
			if err := t.writeFrame(conn, textMessage{Event: controlText, Content: request.Text}); err != nil {
				writeErr = stack.Wrap(fmt.Errorf("bytedance: send text: %w", err))
			} else {
				current.tracker.AddText(request.Text)
			}
		}
		if writeErr == nil && request.Final {
			if err := t.writeFrame(conn, eventMessage{Event: controlFlush}); err != nil {
				writeErr = stack.Wrap(fmt.Errorf("bytedance: send flush: %w", err))
			} else {
				current.final = true
				current.flushed = true
			}
		}
	} else {
		if request.Text != "" {
			current.pending.WriteString(request.Text)
		}
		if request.Final {
			current.final = true
		}
	}
	if writeErr != nil {
		if opened {
			t.mu.Lock()
			delete(t.byID, current.tracker.ID)
			if t.active == current {
				t.active = nil
			} else {
				t.queue = slices.DeleteFunc(t.queue, func(u *utterance) bool { return u == current })
			}
			t.mu.Unlock()
			current.announce()
		}
		t.requestMu.Unlock()
		_ = conn.Close()
		return writeErr
	}
	t.requestMu.Unlock()

	if reconnected {
		t.emitter.Send(tts.Connected{Provider: ProviderName, Model: t.options.Model, At: time.Now()})
	}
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

// Interrupt stops every utterance in flight. A session's reuse after interrupt is not
// documented, so the connection is dropped and the next utterance opens a fresh one.
func (t *TTS) Interrupt() error {
	t.requestMu.Lock()

	t.mu.Lock()
	if t.state == connShutdown {
		t.mu.Unlock()
		t.requestMu.Unlock()
		return nil
	}
	conn := t.conn
	outstanding := t.takeAllLocked()
	if conn != nil && t.conn == conn {
		t.conn = nil
		t.state = connDisconnected
		t.readDone = nil
	}
	t.mu.Unlock()

	var writeErr error
	if conn != nil && len(outstanding) > 0 {
		writeErr = t.writeFrame(conn, eventMessage{Event: controlInterrupt})
	}
	if conn != nil {
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
			time.Now().Add(closeSendWait))
		_ = conn.Close()
	}
	t.requestMu.Unlock()

	t.settleInterrupted(outstanding)
	if writeErr != nil {
		return stack.Wrap(fmt.Errorf("bytedance: interrupt: %w", writeErr))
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
	ended := t.readDone
	t.conn = nil
	t.readDone = nil
	t.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	t.doneOnce.Do(func() { close(t.done) })

	// Unblock a write stuck under requestMu before waiting on it.
	if conn != nil {
		if raw := conn.UnderlyingConn(); raw != nil {
			_ = raw.SetWriteDeadline(time.Now())
		}
	}

	t.requestMu.Lock()
	t.mu.Lock()
	outstanding := t.takeAllLocked()
	t.mu.Unlock()

	if conn != nil {
		if raw := conn.UnderlyingConn(); raw != nil {
			_ = raw.SetWriteDeadline(time.Now().Add(min(t.options.CloseTimeout, closeSendWait)))
		}
		// Best effort during session teardown.
		if err := t.writeFrame(conn, eventMessage{Event: controlClose}); err != nil {
			t.logger.Debug("close event not delivered", "error", err)
		}
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
			time.Now().Add(closeSendWait))
		_ = conn.Close()
	}
	t.requestMu.Unlock()

	if ended != nil {
		select {
		case <-ended:
		case <-time.After(t.options.CloseTimeout):
			t.logger.Debug("timed out waiting for reader to exit")
		}
	}

	deadline := time.Now().Add(min(t.options.CloseTimeout, closeSendWait))
	for _, current := range outstanding {
		if !current.waitAnnouncedWithin(time.Until(deadline)) {
			t.logger.Debug("skipped unannounced utterance on close", "synthesis_id", current.tracker.ID)
			continue
		}
		_ = t.emitter.SendWithin(current.tracker.Complete(ProviderName, t.options.Model, true), time.Until(deadline))
	}
	_ = t.emitter.SendWithin(tts.Disconnected{
		Provider: ProviderName,
		Model:    t.options.Model,
		Clean:    true,
		At:       time.Now(),
	}, min(t.options.CloseTimeout, closeSendWait))
	t.emitter.Close()
	return nil
}

// Provider implements tts.TTS.
func (t *TTS) Provider() string { return ProviderName }

// Model implements tts.TTS.
func (t *TTS) Model() string { return t.options.Model }

// Voice is the voice id the connection is bound to.
func (t *TTS) Voice() string { return t.options.VoiceID }

// Streaming reports true: the socket accepts incremental text and streams audio back.
func (t *TTS) Streaming() bool { return true }

// Performs reports true: the model acts square-bracketed audio tags rather than reading
// them out.
func (t *TTS) Performs() bool { return true }

// Prompt tells the model writing the lines which audio tags this voice performs.
func (t *TTS) Prompt() string { return AudioTagPrompt }

// SampleRate is the rate the audio comes back at.
func (t *TTS) SampleRate() int { return t.options.SampleRate }

// Client exposes the underlying WebSocket so callers can use the API directly.
func (t *TTS) Client() *websocket.Conn {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.conn
}

func (t *TTS) url() string {
	return strings.TrimSuffix(t.options.BaseURL, "/") + fmt.Sprintf(streamPath, url.PathEscape(t.options.VoiceID))
}

func (t *TTS) writeFrame(conn *websocket.Conn, message any) error {
	payload, err := json.Marshal(message)
	if err != nil {
		return stack.Wrap(err)
	}
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if conn == nil {
		return stack.Wrap(errors.New("not connected"))
	}
	return stack.Wrap(conn.WriteMessage(websocket.TextMessage, payload))
}

// takeAllLocked removes active and queued utterances, marking them interrupted. The
// caller holds mu.
func (t *TTS) takeAllLocked() []*utterance {
	outstanding := make([]*utterance, 0, 1+len(t.queue))
	if t.active != nil {
		t.active.state = utteranceInterrupted
		outstanding = append(outstanding, t.active)
	}
	for _, current := range t.queue {
		current.state = utteranceInterrupted
		outstanding = append(outstanding, current)
	}
	clear(t.byID)
	t.active = nil
	t.queue = nil
	t.carry = nil
	return outstanding
}

func (t *TTS) settleInterrupted(outstanding []*utterance) {
	for _, current := range outstanding {
		current.waitAnnounced(t.done)
		t.emitter.Send(current.tracker.Complete(ProviderName, t.options.Model, true))
	}
}

// readLoop turns server events into provider events until the connection ends.
func (t *TTS) readLoop(conn *websocket.Conn) {
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.handleReadError(conn, err)
			return
		}
		var message serverMessage
		if err := json.Unmarshal(raw, &message); err != nil {
			t.logger.Debug("undecodable frame", "error", err)
			continue
		}
		t.handleMessage(conn, message)
	}
}

func (t *TTS) handleReadError(conn *websocket.Conn, err error) {
	t.requestMu.Lock()
	t.mu.Lock()
	if t.state == connShutdown || t.conn != conn {
		t.mu.Unlock()
		t.requestMu.Unlock()
		return
	}
	t.conn = nil
	t.state = connDisconnected
	t.readDone = nil
	outstanding := t.takeAllLocked()
	t.mu.Unlock()
	_ = conn.Close()
	t.requestMu.Unlock()

	if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		t.settleInterrupted(outstanding)
		t.emitter.Send(tts.Disconnected{
			Provider: ProviderName,
			Model:    t.options.Model,
			Clean:    true,
			At:       time.Now(),
		})
		return
	}
	for _, current := range outstanding {
		current.waitAnnounced(t.done)
	}
	activeID := ""
	if len(outstanding) > 0 {
		activeID = outstanding[0].tracker.ID
	}
	t.emitter.Send(tts.Error{
		Provider:    ProviderName,
		Model:       t.options.Model,
		SynthesisID: activeID,
		Err:         providerfailure.Wrap(err),
		Context:     "read",
		Fatal:       true,
	})
	t.settleInterrupted(outstanding)
}

// connectionFailed handles a write failure on the active connection, settling everything
// in flight the way a read failure would.
func (t *TTS) connectionFailed(conn *websocket.Conn, err error) {
	t.requestMu.Lock()
	t.mu.Lock()
	if t.state == connShutdown || t.conn != conn {
		t.mu.Unlock()
		t.requestMu.Unlock()
		return
	}
	t.conn = nil
	t.state = connDisconnected
	t.readDone = nil
	outstanding := t.takeAllLocked()
	t.mu.Unlock()
	_ = conn.Close()
	t.requestMu.Unlock()

	for _, current := range outstanding {
		current.waitAnnounced(t.done)
	}
	activeID := ""
	if len(outstanding) > 0 {
		activeID = outstanding[0].tracker.ID
	}
	t.emitter.Send(tts.Error{
		Provider:    ProviderName,
		Model:       t.options.Model,
		SynthesisID: activeID,
		Err:         providerfailure.Wrap(err),
		Context:     "write",
		Fatal:       true,
	})
	t.settleInterrupted(outstanding)
}

func (t *TTS) handleMessage(conn *websocket.Conn, message serverMessage) {
	switch message.Event {
	case eventReady:
		t.logger.Debug("session ready", "session_id", message.SessionID)
	case eventAudio:
		t.handleAudio(conn, message)
	case eventFinal:
		t.handleFinal(conn, message)
	case eventError:
		t.handleServerError(conn, message)
	case eventAlignment:
		// Subtitle timestamps are not requested.
	default:
		if message.Event == "" && message.Message != "" {
			t.handleServerError(conn, message)
			return
		}
		t.logger.Debug("unhandled frame", "event", message.Event)
	}
}

func (t *TTS) handleAudio(conn *websocket.Conn, message serverMessage) {
	t.mu.Lock()
	if t.conn != conn || t.state != connConnected {
		t.mu.Unlock()
		return
	}
	current := t.active
	t.mu.Unlock()
	if current == nil {
		t.logger.Debug("audio arrived with nothing in flight", "bytes", len(message.Audio))
		return
	}

	raw, err := base64.StdEncoding.DecodeString(message.Audio)
	if err != nil {
		t.emitter.Send(tts.Error{
			Provider:    ProviderName,
			Model:       t.options.Model,
			SynthesisID: current.tracker.ID,
			Err:         providerfailure.Wrap(fmt.Errorf("decode audio: %w", err)),
			Context:     "audio",
		})
		return
	}

	t.mu.Lock()
	block := append(t.carry, raw...)
	if len(block)%2 != 0 {
		t.carry = append([]byte(nil), block[len(block)-1:]...)
		block = block[:len(block)-1]
	} else {
		t.carry = nil
	}
	still := t.active == current && current.state == utteranceActive
	t.mu.Unlock()
	if !still || len(block) == 0 {
		return
	}

	current.waitAnnounced(t.done)
	t.emitter.Send(current.tracker.Chunk(audio.FromBytes(block, t.options.SampleRate, 1)))
}

func (t *TTS) handleFinal(conn *websocket.Conn, message serverMessage) {
	var old *utterance
	var queued []*utterance
	var next *utterance
	var nextPending string
	var nextFinal bool
	var nextErr error
	var closeConn bool

	t.requestMu.Lock()

	t.mu.Lock()
	if t.conn != conn || t.state != connConnected {
		t.mu.Unlock()
		t.requestMu.Unlock()
		return
	}
	switch message.Reason {
	case finalFlushed:
		old = t.active
		if old != nil {
			delete(t.byID, old.tracker.ID)
			t.active = nil
			t.carry = nil
		}
		if len(t.queue) > 0 {
			next = t.queue[0]
			t.queue = t.queue[1:]
			t.active = next
			next.state = utteranceActive
			t.carry = nil
			nextPending = next.pending.String()
			next.pending.Reset()
			nextFinal = next.final
		}
	case finalInterrupted, finalClosed:
		if t.active != nil {
			t.active.state = utteranceInterrupted
			old = t.active
			delete(t.byID, old.tracker.ID)
			t.active = nil
		}
		for _, current := range t.queue {
			current.state = utteranceInterrupted
			delete(t.byID, current.tracker.ID)
			queued = append(queued, current)
		}
		t.queue = nil
		t.carry = nil
		t.conn = nil
		t.state = connDisconnected
		t.readDone = nil
		closeConn = true
	default:
		t.mu.Unlock()
		t.requestMu.Unlock()
		t.logger.Debug("unknown final reason", "reason", message.Reason)
		return
	}
	t.mu.Unlock()

	if next != nil {
		if nextPending != "" {
			if err := t.writeFrame(conn, textMessage{Event: controlText, Content: nextPending}); err != nil {
				nextErr = stack.Wrap(fmt.Errorf("bytedance: send text: %w", err))
			} else {
				next.tracker.AddText(nextPending)
			}
		}
		if nextErr == nil && nextFinal {
			if err := t.writeFrame(conn, eventMessage{Event: controlFlush}); err != nil {
				nextErr = stack.Wrap(fmt.Errorf("bytedance: send flush: %w", err))
			} else {
				next.flushed = true
			}
		}
	}
	t.requestMu.Unlock()

	if closeConn {
		_ = conn.Close()
	}
	if old != nil {
		old.waitAnnounced(t.done)
		interrupted := message.Reason == finalInterrupted || message.Reason == finalClosed
		t.emitter.Send(old.tracker.Complete(ProviderName, t.options.Model, interrupted))
	}
	for _, current := range queued {
		current.waitAnnounced(t.done)
		t.emitter.Send(current.tracker.Complete(ProviderName, t.options.Model, true))
	}
	if nextErr != nil {
		t.connectionFailed(conn, nextErr)
	}
}

func (t *TTS) handleServerError(conn *websocket.Conn, message serverMessage) {
	text := describeError(message)

	t.requestMu.Lock()
	t.mu.Lock()
	if t.conn != conn || t.state != connConnected {
		t.mu.Unlock()
		t.requestMu.Unlock()
		return
	}
	t.conn = nil
	t.state = connDisconnected
	t.readDone = nil
	outstanding := t.takeAllLocked()
	activeID := ""
	if len(outstanding) > 0 {
		activeID = outstanding[0].tracker.ID
	}
	t.mu.Unlock()
	_ = conn.Close()
	t.requestMu.Unlock()

	for _, current := range outstanding {
		current.waitAnnounced(t.done)
	}
	t.emitter.Send(tts.Error{
		Provider:    ProviderName,
		Model:       t.options.Model,
		SynthesisID: activeID,
		Err:         providerfailure.Wrap(errors.New(text)),
		Context:     "server",
		Fatal:       true,
	})
	t.settleInterrupted(outstanding)
}

func describeError(message serverMessage) string {
	if message.Error != nil {
		parts := make([]string, 0, 4)
		for _, part := range []string{message.Error.Type, message.Error.Code, message.Error.Message} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		if message.Error.Param != "" {
			parts = append(parts, "param="+message.Error.Param)
		}
		if len(parts) > 0 {
			return strings.Join(parts, ": ")
		}
	}
	if message.Message != "" {
		return message.Message
	}
	return "bytedance rejected the request"
}
