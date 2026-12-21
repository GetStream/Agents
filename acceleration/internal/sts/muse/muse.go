// Package muse implements the sts.STS contract over Meta's Muse Realtime Voice, at
// wss://api.meta.ai/v1/voice/realtime.
//
// The events are OpenAI Realtime's names inside an envelope: every frame, both ways, is
// {event_id, type, message}, where message repeats the type and holds the fields. The first
// frame carries the key and configures the whole session. There is no session.update, so
// the instructions, the voice and everything else are fixed for the call.
//
// Replies are audio with a transcript of each side, and the model stops a reply on its own
// when it hears the caller, reporting the reply done as cancelled. It calls no function
// itself: it hands work to a delegate, either the application's own agent, which is told a
// request is pending with no tool name or arguments, or a Muse reasoning model billed by the
// token on top of the voice. Neither is a tool call this contract can carry at the voice's
// price, so no delegation is configured and the model answers from what it knows. It takes
// no typed turn from the caller either: the one text item it takes from a user is a
// developer instruction, which is what Prompt sends.
//
// Audio goes both ways at 24 kHz, the only rate the handshake takes, so the caller's is
// resampled up. The server drops a client that sends nothing for about two minutes, and it
// hears a turn end only in audio that keeps arriving, so silence fills the time nobody spoke.
package muse

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// ProviderName is the stable name used in routing config and stats. It is the one Muse Voice
// Transcribe has, since it is the same vendor on the same key.
const ProviderName = "muse"

// DefaultModel is the only speech-to-speech model Meta serves.
const DefaultModel = "muse-realtime-voice-1.0"

// DefaultURL is the realtime voice socket.
const DefaultURL = "wss://api.meta.ai/v1/voice/realtime"

// DefaultVoice is the voice a session speaks in when it names none, or names one Meta does
// not have.
const DefaultVoice = "jade"

// SampleRate is the rate both ways. The handshake refuses any other input rate with
// "must be 24000" (probed 2026-12-17).
const SampleRate = 24_000

// MaxDuration is how long Meta lets one session run before it closes the socket with 1008.
const MaxDuration = 60 * time.Minute

const apiKeyEnvVar = "META_API_KEY"

// The session is fed silence whenever the caller's audio has stopped for fillAfter and the
// audio sent has fallen that far behind the clock, so the server keeps hearing time pass
// without ever receiving audio faster than real time, which closes the session.
const (
	fillTick  = 100 * time.Millisecond
	fillAfter = 200 * time.Millisecond
)

// closeGrace bounds how long Close waits for the consumer to take the events that settle the
// session, and how long the close frame may take to write.
const closeGrace = 2 * time.Second

// Client event types.
const (
	eventAudioAppend    = "input_audio_buffer.append"
	eventItemCreate     = "conversation.item.create"
	eventResponseCreate = "response.create"
	eventResponseCancel = "response.cancel"
)

// Server event types.
const (
	eventSessionCreated  = "session.created"
	eventSpeechStarted   = "input_audio_buffer.speech_started"
	eventSpeechStopped   = "input_audio_buffer.speech_stopped"
	eventInputDelta      = "conversation.item.input_audio_transcription.delta"
	eventInputCompleted  = "conversation.item.input_audio_transcription.completed"
	eventResponseCreated = "response.created"
	eventAudioDelta      = "response.output_audio.delta"
	eventTranscriptDelta = "response.output_audio_transcript.delta"
	eventTranscriptDone  = "response.output_audio_transcript.done"
	eventResponseDone    = "response.done"
	eventSafetyViolation = "safety_violation"
	eventError           = "error"
)

const (
	statusCancelled      = "cancelled"
	statusFailed         = "failed"
	paramAccessToken     = "authorization.access_token"
	audioFormatPCM       = "audio/pcm"
	vadNative            = "native_vad"
	roleDeveloper        = "developer"
	itemTypeInstruction  = "instruction"
	contentTypeInputText = "input_text"
	sessionIDQueryParam  = "session_id"
	eventIDPrefix        = "evt_"
	clientCloseReason    = "session ended"
	handshakeTimeout     = 30 * time.Second
)

// Options configures the provider. APIKey falls back to META_API_KEY.
type Options struct {
	APIKey string
	Model  string
	URL    string
	// Voice is the ID of one of Meta's voices, such as rain. Empty is DefaultVoice.
	Voice string
	// Instructions are added to Meta's own, and are fixed for the session.
	Instructions string
	// HandshakeTimeout bounds the connect and the wait for session.created.
	HandshakeTimeout time.Duration
	Logger           *slog.Logger
}

// clientFrame is the envelope of every client event. The server acts on the type in
// message, which repeats the one outside it.
type clientFrame struct {
	EventID string        `json:"event_id"`
	Type    string        `json:"type"`
	Message clientMessage `json:"message"`
}

type clientMessage struct {
	Type  string `json:"type"`
	Audio string `json:"audio,omitempty"`
	Item  *item  `json:"item,omitempty"`
}

// item is a developer instruction, the one conversation item this package sends.
type item struct {
	Type    string    `json:"type"`
	Role    string    `json:"role"`
	Content []content `json:"content"`
}

type content struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// handshake is the first frame, which authenticates and configures the session.
type handshake struct {
	Model         string        `json:"model"`
	Authorization authorization `json:"authorization"`
	Session       sessionConfig `json:"session"`
}

// authorization carries the key on its own, with no Bearer prefix.
type authorization struct {
	AccessToken string `json:"access_token"`
}

type sessionConfig struct {
	Instructions string      `json:"instructions,omitempty"`
	Audio        audioConfig `json:"audio"`
}

type audioConfig struct {
	Input  audioInput  `json:"input"`
	Output audioOutput `json:"output"`
}

type audioInput struct {
	Format        audioFormat   `json:"format"`
	TurnDetection turnDetection `json:"turn_detection"`
}

// turnDetection leaves the end of a turn to the model and has it reply at once. Its
// endpointing_delay_ms is not sent: 200 and 1000 ended the same turn within 0.2 and 0.5
// seconds of its last word (probed 2026-12-17), so it is not a silence timer a caller could
// be promised.
type turnDetection struct {
	CreateResponse bool        `json:"create_response"`
	VADSettings    vadSettings `json:"vad_settings"`
}

type vadSettings struct {
	Type string `json:"type"`
}

type audioOutput struct {
	Format audioFormat `json:"format"`
	Voice  string      `json:"voice,omitempty"`
}

type audioFormat struct {
	Type string `json:"type"`
	Rate int    `json:"rate"`
}

type serverFrame struct {
	Message serverEvent `json:"message"`
}

// serverEvent is the message of a server event. Only the fields this package reads are here.
type serverEvent struct {
	Type          string        `json:"type"`
	Session       *sessionState `json:"session"`
	ItemID        string        `json:"item_id"`
	ResponseID    string        `json:"response_id"`
	Delta         string        `json:"delta"`
	Transcript    string        `json:"transcript"`
	AudioStartMs  *int64        `json:"audio_start_ms"`
	AudioEndMs    *int64        `json:"audio_end_ms"`
	Response      *response     `json:"response"`
	Error         *apiError     `json:"error"`
	ViolationType string        `json:"violation_type"`
}

// sessionState is what session.created reports of the settings in effect.
type sessionState struct {
	Audio struct {
		Output struct {
			Voice string `json:"voice"`
		} `json:"output"`
	} `json:"audio"`
}

type response struct {
	ID            string         `json:"id"`
	Status        string         `json:"status"`
	StatusDetails *statusDetails `json:"status_details"`
}

type statusDetails struct {
	Error *apiError `json:"error"`
}

type apiError struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Param   string `json:"param"`
}

func (e *apiError) Error() string {
	switch {
	case e.Code != "":
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	case e.Type != "":
		return fmt.Sprintf("%s: %s", e.Type, e.Message)
	default:
		return e.Message
	}
}

type lifecycle uint8

const (
	unstarted lifecycle = iota
	dialing
	running
	closed
)

// STS is a Muse Realtime Voice conversation.
type STS struct {
	options Options
	keys    *keypool.Pool
	logger  *slog.Logger
	emitter *sts.Emitter

	// writeMu serialises writes, since a websocket connection allows one writer, and guards
	// the audio clock and event sequence: clockStart is when the session opened, sent the
	// samples written since, and lastCaller when the caller's own audio last went up.
	writeMu    sync.Mutex
	clockStart time.Time
	sent       int64
	lastCaller time.Time
	eventSeq   uint64

	// stopFill stops the silence filler, and filling is what Close waits for so no silence
	// is written after it.
	stopFill     chan struct{}
	stopFillOnce sync.Once
	filling      sync.WaitGroup

	mu              sync.Mutex
	state           lifecycle
	conn            *websocket.Conn
	readDone        chan struct{}
	cancelHandshake context.CancelFunc
	// call is the context Start got, without its cancel, which the events that settle the
	// session are sent under once it closes.
	call context.Context
	// voice is the one session.created reports, which is DefaultVoice for an ID Meta lacks.
	voice string
	// openedAt is when session.created arrived, which Meta bills from, and finalReported
	// whether the seconds of the session have been reported for the last time.
	openedAt      time.Time
	finalReported bool
	participant   sts.Participant
	// heardAt is when the caller last stopped, which the next reply is timed from.
	heardAt    time.Time
	turn       *sts.Turn
	generation int
	// cancelled is whether Interrupt cut the reply in flight, whose audio still arriving is
	// then dropped until its response.done settles it.
	cancelled bool
}

// New validates the options and returns an unstarted provider.
func New(options Options) (*STS, error) {
	keys := keypool.FromEnv(options.APIKey, apiKeyEnvVar).Pin()
	if keys.Len() == 0 {
		return nil, stack.Wrap(fmt.Errorf("muse: api key is required (set %s)", apiKeyEnvVar))
	}
	if options.Model == "" {
		options.Model = DefaultModel
	}
	if options.URL == "" {
		options.URL = DefaultURL
	}
	if !strings.HasPrefix(options.URL, "ws://") && !strings.HasPrefix(options.URL, "wss://") {
		return nil, stack.Wrap(fmt.Errorf("muse: url must be ws:// or wss://, got %s", options.URL))
	}
	if options.Voice == "" {
		options.Voice = DefaultVoice
	}
	if options.HandshakeTimeout == 0 {
		options.HandshakeTimeout = handshakeTimeout
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &STS{
		options:  options,
		keys:     keys,
		logger:   logger.With("provider", ProviderName, "model", options.Model),
		emitter:  sts.NewEmitter(sts.EmitterBuffer),
		stopFill: make(chan struct{}),
		voice:    options.Voice,
	}, nil
}

// CapabilitiesFor is what a Muse Realtime Voice model can be asked for.
//
// It writes down both sides, always. Its turn detector has no setting that behaves as a
// silence timer, and it stops speaking when it hears the caller, so it is neither tunable
// nor full duplex. It takes no typed turn, calls no tool (see the package comment) and sees
// nothing, and nothing in the session changes once it is open. Meta bills the seconds the
// session is connected rather than its replies, and says only a total of tokens per reply.
func CapabilitiesFor(string) sts.Capabilities {
	return sts.Capabilities{
		InputTranscript:  true,
		OutputTranscript: true,
		SessionBilled:    true,
		MaxDuration:      MaxDuration,
	}
}

// Start dials the socket and sends the handshake. It returns once the server has answered it
// with session.created, since audio sent before that is refused.
func (s *STS) Start(ctx context.Context) error {
	dialCtx, cancelDial := context.WithCancel(ctx)
	defer cancelDial()

	s.mu.Lock()
	switch s.state {
	case closed:
		s.mu.Unlock()
		return stack.Wrap(errors.New("muse: session closed"))
	case dialing, running:
		s.mu.Unlock()
		return stack.Wrap(errors.New("muse: already started"))
	}
	s.state = dialing
	s.cancelHandshake = cancelDial
	s.mu.Unlock()

	rollback := func(err error) error {
		s.mu.Lock()
		if s.state == dialing {
			s.state = unstarted
		}
		s.cancelHandshake = nil
		s.mu.Unlock()
		return err
	}

	sessionID := uuid.NewString()
	dialer := &websocket.Dialer{HandshakeTimeout: s.options.HandshakeTimeout}
	conn, response, key, err := s.keys.Dial(dialCtx, dialer, func(string) (string, http.Header) {
		return s.endpoint(sessionID), nil
	})
	if err != nil {
		if response != nil {
			if response.Body != nil {
				// The body is unread; only the status code is surfaced in the error.
				_ = response.Body.Close()
			}
			return rollback(stack.Wrap(fmt.Errorf("muse: dial: %w (http %d)", err, response.StatusCode)))
		}
		return rollback(stack.Wrap(fmt.Errorf("muse: dial: %w", err)))
	}
	// Interrupt an in-flight handshake read immediately if ctx or Close cancels dialCtx.
	stop := context.AfterFunc(dialCtx, func() { _ = conn.Close() })
	voice, err := s.handshake(dialCtx, conn, key)
	if !stop() && err == nil {
		err = stack.Wrap(fmt.Errorf("muse: handshake cancelled: %w", dialCtx.Err()))
	}
	if err != nil {
		// Teardown after a failed handshake; the handshake error is what the caller needs.
		_ = conn.Close()
		return rollback(err)
	}

	s.mu.Lock()
	if s.state != dialing {
		s.mu.Unlock()
		// Close won the race while the handshake was in flight; drop the unused socket.
		_ = conn.Close()
		return stack.Wrap(errors.New("muse: session closed"))
	}
	now := time.Now()
	readDone := make(chan struct{})
	s.conn = conn
	s.readDone = readDone
	s.cancelHandshake = nil
	s.state = running
	s.call = context.WithoutCancel(ctx)
	s.openedAt = now
	if voice != s.voice {
		s.logger.Warn("the session speaks in another voice than the one asked for", "asked", s.voice, "voice", voice)
		s.voice = voice
	}
	s.filling.Add(1)
	s.mu.Unlock()
	s.writeMu.Lock()
	s.clockStart, s.lastCaller = now, now
	s.writeMu.Unlock()

	s.logger.Debug("session opened", "muse_session", sessionID)
	s.emitter.Send(sts.Connected{Provider: ProviderName, Model: s.options.Model, At: now})
	goroutine.Go(ctx, func() {
		defer close(readDone)
		s.readLoop(conn)
	})
	goroutine.Go(ctx, func() { s.fillSilence(conn) })
	return nil
}

// endpoint is the socket URL with an ID of ours, which Meta logs with the session so a bug
// report can name it.
func (s *STS) endpoint(sessionID string) string {
	separator := "?"
	if strings.Contains(s.options.URL, "?") {
		separator = "&"
	}
	return s.options.URL + separator + sessionIDQueryParam + "=" + url.QueryEscape(sessionID)
}

// handshake sends the configuration and waits for session.created, returning the voice it
// reports. A refused handshake is an error event, after which the server closes with 1008.
func (s *STS) handshake(ctx context.Context, conn *websocket.Conn, key string) (string, error) {
	frame := handshake{
		Model:         s.options.Model,
		Authorization: authorization{AccessToken: key},
		Session: sessionConfig{
			Instructions: s.options.Instructions,
			Audio: audioConfig{
				Input: audioInput{
					Format:        audioFormat{Type: audioFormatPCM, Rate: SampleRate},
					TurnDetection: turnDetection{CreateResponse: true, VADSettings: vadSettings{Type: vadNative}},
				},
				Output: audioOutput{
					Format: audioFormat{Type: audioFormatPCM, Rate: SampleRate},
					Voice:  s.options.Voice,
				},
			},
		},
	}
	if err := s.writeJSON(conn, frame); err != nil {
		return "", fmt.Errorf("muse: send handshake: %w", err)
	}

	if err := conn.SetReadDeadline(time.Now().Add(s.options.HandshakeTimeout)); err != nil {
		return "", stack.Wrap(fmt.Errorf("muse: read handshake: %w", err))
	}
	// gorilla's SetReadDeadline only stores the time and always returns nil.
	defer func() { _ = conn.SetReadDeadline(time.Time{}) }()
	_, raw, err := conn.ReadMessage()
	if err != nil {
		return "", stack.Wrap(fmt.Errorf("muse: read handshake: %w", err))
	}
	var created serverFrame
	if err := json.Unmarshal(raw, &created); err != nil {
		return "", stack.Wrap(fmt.Errorf("muse: decode handshake: %w", err))
	}
	switch created.Message.Type {
	case eventSessionCreated:
	case eventError:
		failure := created.Message.Error
		if failure == nil {
			failure = &apiError{Message: strings.TrimSpace(string(raw))}
		}
		if failure.Param == paramAccessToken {
			s.keys.InvalidKey(ctx)
		}
		return "", stack.Wrap(providerfailure.Wrap(fmt.Errorf("muse: session refused: %w", failure)))
	default:
		return "", stack.Wrap(fmt.Errorf("muse: expected %s, got %s", eventSessionCreated, created.Message.Type))
	}
	voice := s.options.Voice
	if session := created.Message.Session; session != nil && session.Audio.Output.Voice != "" {
		voice = session.Audio.Output.Voice
	}
	return voice, nil
}

// ProcessAudio streams one chunk of the caller's speech. The participant labels whatever the
// model hears in it.
func (s *STS) ProcessAudio(pcm sts.PcmData, participant sts.Participant) error {
	if err := pcm.Validate(sts.InputSampleRate); err != nil {
		return stack.Wrap(fmt.Errorf("muse: %w", err))
	}
	samples := audio.Resample(pcm, SampleRate, 1).Bytes()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	conn, err := s.runningLocked()
	if err == nil {
		s.participant = participant
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.lastCaller = time.Now()
	return s.writeAudio(conn, samples)
}

// SendText is refused: the server rejects a user message item ("doesn't accept role 'user'
// with type 'message'", probed 2026-12-17), and sending the caller's words as a developer
// instruction would give them the application's authority.
func (s *STS) SendText(string, sts.Participant) error { return stack.Wrap(sts.ErrNoText) }

// SendFrame is refused: the model hears and speaks only.
func (s *STS) SendFrame(llm.ImagePart) error { return stack.Wrap(sts.ErrNoImages) }

// SetInstructions is refused. The session's settings are fixed by the handshake, and a
// developer instruction adds to them rather than replacing them.
func (s *STS) SetInstructions(string) error { return stack.Wrap(sts.ErrInstructionsFixed) }

// SetTools is refused: the model calls no tools.
func (s *STS) SetTools([]llm.Tool) error { return stack.Wrap(sts.ErrNoTools) }

// Answer is refused: no tool call was ever made.
func (s *STS) Answer(string, string, error) error { return stack.Wrap(sts.ErrNoTools) }

// Prompt has the model speak now, guided by the text, which goes in as a developer
// instruction and is followed by the request for a reply. A reply in flight finishes first.
func (s *STS) Prompt(text string) error {
	if err := s.send(clientMessage{Type: eventItemCreate, Item: &item{
		Type:    itemTypeInstruction,
		Role:    roleDeveloper,
		Content: []content{{Type: contentTypeInputText, Text: text}},
	}}); err != nil {
		return err
	}
	return s.send(clientMessage{Type: eventResponseCreate})
}

// Interrupt stops the reply in flight. The reply is settled by the response.done its cancel
// brings, and its audio still arriving until then is dropped. playedMs is not sent: the
// server trims what it keeps of the reply by itself and takes no truncate.
func (s *STS) Interrupt(int) error {
	s.mu.Lock()
	if s.turn == nil || s.cancelled {
		s.mu.Unlock()
		return nil
	}
	s.cancelled = true
	s.mu.Unlock()
	return s.send(clientMessage{Type: eventResponseCancel})
}

// Events returns what the model heard and said.
func (s *STS) Events() <-chan sts.Event { return s.emitter.Events() }

// Close ends the session. A reply still in flight is settled as interrupted, and the seconds
// the session was open are reported for the last time, so the session is billed up to here.
func (s *STS) Close() error {
	s.mu.Lock()
	previous := s.state
	s.state = closed
	conn, call, readDone, cancelHandshake := s.conn, s.call, s.readDone, s.cancelHandshake
	s.cancelHandshake = nil
	s.mu.Unlock()
	if previous == closed {
		return nil
	}
	if cancelHandshake != nil {
		cancelHandshake()
	}
	if previous != running {
		s.emitter.Close()
		return nil
	}

	s.stopFiller()
	s.filling.Wait()
	s.writeMu.Lock()
	// A peer that no longer reads cannot hold Close up for longer than closeGrace. The close
	// frame is a courtesy: the socket closes either way, and the read loop reports nothing
	// once the state is closed.
	_ = conn.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, clientCloseReason), time.Now().Add(closeGrace))
	s.writeMu.Unlock()
	// Closing the socket unblocks readLoop immediately; any transport close error is irrelevant during teardown.
	_ = conn.Close()

	// Wait for readLoop to exit before emitting final events so nothing from the socket can
	// arrive after the closing ResponseComplete or final SessionUsage, without holding up Close.
	deadline := time.Now().Add(closeGrace)
	goroutine.Go(call, func() {
		<-readDone
		defer s.emitter.Close()
		s.settle(deadline)
		s.billed(true, deadline)
	})
	return nil
}

// Provider implements sts.STS.
func (s *STS) Provider() string { return ProviderName }

// Model implements sts.STS.
func (s *STS) Model() string { return s.options.Model }

// Voice is the voice the session speaks in, as the server reported it once open.
func (s *STS) Voice() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.voice
}

// SampleRate implements sts.STS.
func (s *STS) SampleRate() int { return SampleRate }

// Capabilities implements sts.STS.
func (s *STS) Capabilities() sts.Capabilities { return CapabilitiesFor(s.options.Model) }

func (s *STS) stopFiller() {
	s.stopFillOnce.Do(func() { close(s.stopFill) })
}

func (s *STS) runningLocked() (*websocket.Conn, error) {
	switch s.state {
	case running:
		return s.conn, nil
	case closed:
		return nil, stack.Wrap(errors.New("muse: session closed"))
	default:
		return nil, stack.Wrap(errors.New("muse: not started"))
	}
}

func (s *STS) send(message clientMessage) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	conn, err := s.runningLocked()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return s.writeEvent(conn, message)
}

// writeEvent wraps a message in its envelope and writes it. The caller holds writeMu.
func (s *STS) writeEvent(conn *websocket.Conn, message clientMessage) error {
	s.eventSeq++
	return s.writeJSON(conn, clientFrame{EventID: fmt.Sprintf("%s%d", eventIDPrefix, s.eventSeq), Type: message.Type, Message: message})
}

func (s *STS) writeJSON(conn *websocket.Conn, frame any) error {
	payload, err := json.Marshal(frame)
	if err != nil {
		return stack.Wrap(fmt.Errorf("muse: encode event: %w", err))
	}
	if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		return stack.Wrap(fmt.Errorf("muse: write: %w", err))
	}
	return nil
}

// writeAudio sends 24 kHz PCM and moves the audio clock on by its length. The caller holds
// writeMu.
func (s *STS) writeAudio(conn *websocket.Conn, pcm []byte) error {
	if err := s.writeEvent(conn, clientMessage{Type: eventAudioAppend, Audio: base64.StdEncoding.EncodeToString(pcm)}); err != nil {
		return err
	}
	s.sent += int64(len(pcm) / 2)
	return nil
}

// fillSilence writes silence each fillTick the session has gone quiet, until Close stops it
// or the connection is gone.
func (s *STS) fillSilence(conn *websocket.Conn) {
	defer s.filling.Done()
	ticker := time.NewTicker(fillTick)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopFill:
			return
		case <-ticker.C:
			if err := s.fillGap(conn); err != nil {
				// The server hung up, which the read loop reports.
				return
			}
		}
	}
}

// fillGap writes the silence the audio is behind the clock by, once the caller has been quiet
// for fillAfter and the gap is at least that long. Audio that arrives late but steadily is
// left alone, so silence never splits a word.
func (s *STS) fillGap(conn *websocket.Conn) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	now := time.Now()
	behind := now.Sub(s.clockStart) - time.Duration(s.sent)*time.Second/SampleRate
	if now.Sub(s.lastCaller) < fillAfter || behind < fillAfter {
		return nil
	}
	// A peer that stopped reading would hold writeMu, and so Close, for as long as it stays
	// silent, so the write is bounded by closeGrace.
	// gorilla's SetWriteDeadline only stores the time and always returns nil.
	_ = conn.SetWriteDeadline(now.Add(closeGrace))
	defer func() { _ = conn.SetWriteDeadline(time.Time{}) }()
	return s.writeAudio(conn, make([]byte, 2*int(int64(behind)*SampleRate/int64(time.Second))))
}

func (s *STS) readLoop(conn *websocket.Conn) {
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			s.handleReadError(err)
			return
		}
		var frame serverFrame
		if err := json.Unmarshal(raw, &frame); err != nil {
			s.logger.Debug("undecodable frame", "error", err, "payload", string(raw))
			continue
		}
		s.handleMessage(frame.Message)
	}
}

// handleReadError settles what the connection was in the middle of, unless Close ended it.
func (s *STS) handleReadError(err error) {
	s.mu.Lock()
	ending := s.state == closed
	s.mu.Unlock()
	if ending {
		return
	}

	s.stopFiller()
	s.settle(time.Time{})
	s.billed(true, time.Time{})
	if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		s.emitter.Send(sts.Disconnected{Provider: ProviderName, Model: s.options.Model, Clean: true, At: time.Now()})
		return
	}
	s.emitter.Send(sts.Error{
		Provider: ProviderName,
		Model:    s.options.Model,
		Err:      providerfailure.Wrap(stack.Wrap(err)),
		Context:  "read",
		Fatal:    true,
	})
}

func (s *STS) handleMessage(event serverEvent) {
	switch event.Type {
	case eventSpeechStarted:
		s.emitter.Send(sts.SpeechStarted{
			Participant:  s.speaker(),
			ItemID:       event.ItemID,
			AudioStartMs: event.AudioStartMs,
			At:           time.Now(),
		})

	case eventSpeechStopped:
		now := time.Now()
		s.mu.Lock()
		if s.turn != nil && !s.cancelled && s.turn.SentMs() == 0 {
			s.turn.HeardAt(now)
		} else {
			s.heardAt = now
		}
		participant := s.participant
		s.mu.Unlock()
		s.emitter.Send(sts.SpeechStopped{Participant: participant, ItemID: event.ItemID, AudioEndMs: event.AudioEndMs, At: now})

	case eventInputDelta:
		if event.Delta != "" {
			s.emitter.Send(sts.InputTranscript{
				Participant:      s.speaker(),
				Mode:             stt.ModeDelta,
				Text:             event.Delta,
				SegmentID:        event.ItemID,
				ProviderFinality: sts.FinalityProvisional,
			})
		}

	case eventInputCompleted:
		if text := strings.TrimSpace(event.Transcript); text != "" {
			s.emitter.Send(sts.InputTranscript{
				Participant:      s.speaker(),
				Mode:             stt.ModeFinal,
				Text:             text,
				SegmentID:        event.ItemID,
				ProviderFinality: sts.FinalityFinal,
				GroupClosed:      true,
			})
		}

	case eventResponseCreated:
		id := ""
		if event.Response != nil {
			id = event.Response.ID
		}
		s.startTurn(id)

	case eventAudioDelta:
		s.speak(event)

	case eventTranscriptDelta:
		if event.Delta == "" {
			return
		}
		turn := s.activeTurn(event.ResponseID)
		if turn == nil {
			return
		}
		turn.Said(event.Delta)
		s.emitter.Send(sts.OutputTranscript{
			ResponseID:       turn.ID,
			Generation:       turn.Generation,
			Mode:             stt.ModeDelta,
			Text:             event.Delta,
			SegmentID:        turn.ID,
			ProviderFinality: sts.FinalityUnspecified,
		})

	case eventTranscriptDone:
		text := strings.TrimSpace(event.Transcript)
		turn := s.activeTurn(event.ResponseID)
		if text == "" || turn == nil {
			return
		}
		s.emitter.Send(sts.OutputTranscript{
			ResponseID:       turn.ID,
			Generation:       turn.Generation,
			Mode:             stt.ModeFinal,
			Text:             text,
			SegmentID:        turn.ID,
			ProviderFinality: sts.FinalityFinal,
			GroupClosed:      true,
		})

	case eventResponseDone:
		s.finishTurn(event.Response)

	case eventSafetyViolation:
		responseID := ""
		if turn := s.activeTurn(""); turn != nil {
			responseID = turn.ID
		}
		s.emitter.Send(sts.Error{
			Provider:   ProviderName,
			Model:      s.options.Model,
			ResponseID: responseID,
			Err:        providerfailure.Wrap(stack.Wrap(fmt.Errorf("muse: safety checks blocked the %s", strings.ToLower(cmp.Or(event.ViolationType, "content"))))),
			Context:    eventSafetyViolation,
		})

	case eventError:
		if event.Error == nil {
			return
		}
		// A rejected event leaves the session open; a rate limit is followed by the close
		// that ends it, which the read loop reports.
		s.emitter.Send(sts.Error{
			Provider: ProviderName,
			Model:    s.options.Model,
			Err:      providerfailure.Wrap(stack.Wrap(event.Error)),
			Context:  "server",
		})

	default:
		s.logger.Debug("unhandled frame", "type", event.Type)
	}
}

// startTurn opens the bookkeeping for a reply. One still open is settled first as cut off,
// since the server opens a reply only once the last is done.
func (s *STS) startTurn(id string) *sts.Turn {
	s.mu.Lock()
	earlier := s.turn
	s.generation++
	turn := sts.NewTurn(id, s.generation, s.heardAt)
	s.heardAt = time.Time{}
	s.turn, s.cancelled = turn, false
	s.mu.Unlock()

	if earlier != nil {
		s.emitter.Send(earlier.Complete(ProviderName, s.options.Model, true, sts.Usage{}))
	}
	s.emitter.Send(sts.ResponseStarted{ResponseID: turn.ID, Generation: turn.Generation, At: time.Now()})
	return turn
}

// speak forwards a piece of the reply's audio, unless Interrupt cut the reply or the piece
// belongs to an earlier response.
func (s *STS) speak(event serverEvent) {
	raw, err := base64.StdEncoding.DecodeString(event.Delta)
	if err != nil {
		s.logger.Debug("undecodable audio", "error", err)
		return
	}
	s.mu.Lock()
	turn, cancelled := s.turn, s.cancelled
	s.mu.Unlock()
	if cancelled {
		return
	}
	if turn != nil && event.ResponseID != "" && event.ResponseID != turn.ID {
		return
	}
	if turn == nil {
		// Audio without a response.created before it: the server skipped the opening frame,
		// which is not a reason to drop what the model said.
		turn = s.startTurn(event.ResponseID)
	}
	s.emitter.Send(turn.Chunk(audio.FromBytes(raw, SampleRate, 1)))
}

// finishTurn settles the reply the server has closed. A reply cancelled, by Interrupt or by
// the caller speaking over it, is settled as interrupted. A done for a reply already settled
// settles nothing.
func (s *STS) finishTurn(done *response) {
	s.mu.Lock()
	turn := s.turn
	if turn == nil || (done != nil && done.ID != "" && done.ID != turn.ID) {
		s.mu.Unlock()
		return
	}
	interrupted := s.cancelled || (done != nil && done.Status == statusCancelled)
	s.turn, s.cancelled = nil, false
	s.mu.Unlock()

	if done != nil && done.Status == statusFailed {
		var failure error = errors.New("muse: the response failed")
		if done.StatusDetails != nil && done.StatusDetails.Error != nil {
			failure = done.StatusDetails.Error
		}
		s.emitter.Send(sts.Error{
			Provider:   ProviderName,
			Model:      s.options.Model,
			ResponseID: turn.ID,
			Err:        providerfailure.Wrap(stack.Wrap(failure)),
			Context:    "response",
		})
	}
	s.emitter.Send(turn.Complete(ProviderName, s.options.Model, interrupted, sts.Usage{}))
	s.billed(false, time.Time{})
}

// settle reports the reply in flight as cut off, for a session that is ending. A deadline
// that is not zero is when the consumer must have taken the event by.
func (s *STS) settle(deadline time.Time) {
	s.mu.Lock()
	turn := s.turn
	s.turn, s.cancelled = nil, false
	s.mu.Unlock()
	if turn == nil {
		return
	}
	s.deliver(turn.Complete(ProviderName, s.options.Model, true, sts.Usage{}), deadline,
		"the reply open at close was not settled: its events were not read")
}

// billed reports the seconds the session has been open. Meta sends no count of its own and
// bills the time from the handshake until the socket closes, per second, silence included,
// so the count is that rule on this side's clock, the last second rounded up. Nothing follows
// the final report.
func (s *STS) billed(final bool, deadline time.Time) {
	s.mu.Lock()
	opened, reported := s.openedAt, s.finalReported
	s.finalReported = reported || final
	s.mu.Unlock()
	if opened.IsZero() || reported {
		return
	}
	seconds := time.Since(opened).Seconds()
	if final {
		seconds = math.Ceil(seconds)
	}
	s.deliver(sts.SessionUsage{Seconds: int64(seconds), Final: final}, deadline,
		"the session's last seconds were not reported: its events were not read")
}

func (s *STS) deliver(event sts.Event, deadline time.Time, undelivered string) {
	if deadline.IsZero() {
		s.emitter.Send(event)
		return
	}
	if !s.emitter.SendWithin(event, time.Until(deadline)) {
		s.logger.Warn(undelivered)
	}
}

// activeTurn returns the reply in flight when it has not been cut and matches responseID.
func (s *STS) activeTurn(responseID string) *sts.Turn {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.turn == nil || s.cancelled || (responseID != "" && responseID != s.turn.ID) {
		return nil
	}
	return s.turn
}

func (s *STS) speaker() sts.Participant {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.participant
}
