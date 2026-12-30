// Package bytedance implements the stt.STT contract on top of ByteDance's Seed ASR 2.5
// streaming speech recognition on Volcengine's binary WebSocket protocol.
//
// A session opens with a JSON full-client request describing 16 kHz mono PCM and then sends
// each audio chunk in a binary frame carrying a positive sequence number. The final empty
// audio frame carries a negative sequence number, which asks the server to flush what it is
// still holding. Server responses carry JSON results: an utterance still in progress is a
// replacement hypothesis, and a definite utterance is a settled transcript.
package bytedance

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// ProviderName is the stable name used in routing config and stats.
const ProviderName = "bytedance"

// DefaultModel is the API id Seed ASR 2.5 is reached under.
// TODO(verify): the supplied API id is unverified.
const DefaultModel = "volc.seedasr.auc"

// DefaultURL is Volcengine's streaming speech recognition socket.
const DefaultURL = "wss://openspeech.bytedance.com/api/v3/sauc/bigmodel"

// Environment variables holding the two Volcengine credentials.
const (
	apiKeyEnvVar = "BYTEDANCE_API_KEY"
	appKeyEnvVar = "BYTEDANCE_APP_KEY"
)

// Frame header constants of Volcengine's binary protocol.
const (
	protocolVersion = 0b0001
	headerSizeWords = 0b0001
)

// Message types.
const (
	messageFullClientRequest  = 0b0001
	messageAudioOnlyRequest   = 0b0010
	messageFullServerResponse = 0b1001
	messageAudioOnlyResponse  = 0b1010
	messageServerAck          = 0b1011
	messageServerError        = 0b1111
)

// Message-type-specific flags.
const (
	flagNoSequence           = 0b0000
	flagPositiveSequence     = 0b0001
	flagNegativeSequence     = 0b0010
	flagNegativeWithSequence = 0b0011
	flagSequencePresent      = 0b0001
	flagLastPacket           = 0b0010
)

// Serialization and compression values.
const (
	serializationJSON = 0b0001
	compressionNone   = 0b0000
	compressionGzip   = 0b0001
)

// closeSendWait bounds the teardown send so Close cannot deadlock if the consumer stopped
// draining Events.
const closeSendWait = 250 * time.Millisecond

// Options configures the provider. APIKey falls back to BYTEDANCE_API_KEY and AppKey to
// BYTEDANCE_APP_KEY.
type Options struct {
	// APIKey is the Volcengine access key, sent as X-Api-Access-Key.
	APIKey string
	// AppKey is the Volcengine app key, sent as X-Api-App-Key when set.
	AppKey string
	// Model is the API id reported in stats and sent as X-Api-Resource-Id.
	Model string
	// URL is the full WebSocket endpoint. BaseURL is the instance's regional base URL, used
	// only when URL is empty.
	URL     string
	BaseURL string
	// HandshakeTimeout bounds the initial connect.
	HandshakeTimeout time.Duration
	// FlushTimeout bounds how long Close waits for the transcript of whatever audio the
	// server is still holding.
	FlushTimeout time.Duration
	Logger       *slog.Logger
}

// clientRequest is the JSON payload of the opening full-client frame.
type clientRequest struct {
	Audio   audioConfig   `json:"audio"`
	Request requestConfig `json:"request"`
}

type audioConfig struct {
	Format  string `json:"format"`
	Codec   string `json:"codec"`
	Rate    int    `json:"rate"`
	Bits    int    `json:"bits"`
	Channel int    `json:"channel"`
}

type requestConfig struct {
	ModelName      string `json:"model_name,omitempty"`
	EnableITN      bool   `json:"enable_itn"`
	EnablePunc     bool   `json:"enable_punc"`
	ShowUtterances bool   `json:"show_utterances"`
}

// serverMessage is a decoded JSON payload of a full server response.
type serverMessage struct {
	AudioInfo audioInfo    `json:"audio_info"`
	Result    result       `json:"result"`
	Error     *serverError `json:"error,omitempty"`
	// final is set from the frame header rather than the payload, so a response that ends
	// the stream is known to be the last even when it carries no definite utterance.
	final bool
}

type audioInfo struct {
	Duration int64 `json:"duration"`
}

type result struct {
	Text       string      `json:"text"`
	Utterances []utterance `json:"utterances"`
}

type utterance struct {
	Text      string `json:"text"`
	Definite  bool   `json:"definite"`
	StartTime int64  `json:"start_time"`
	EndTime   int64  `json:"end_time"`
	Language  string `json:"language,omitempty"`
}

type serverError struct {
	Message string `json:"message"`
	Code    int    `json:"code,omitempty"`
}

// frame is one decoded binary WebSocket frame.
type frame struct {
	messageType int
	flags       int
	sequence    int32
	payload     []byte
	last        bool
}

// STT is a Seed ASR streaming speech-to-text session.
type STT struct {
	options Options
	keys    *keypool.Pool
	logger  *slog.Logger
	emitter *stt.Emitter

	conn *websocket.Conn
	// writeMu serialises writes: a websocket connection allows only one writer.
	writeMu sync.Mutex

	// finished is closed when the server sends the response to the end of the audio.
	finished     chan struct{}
	finishedOnce sync.Once
	readDone     chan struct{}

	mu sync.Mutex
	// participant is the speaker of the most recent audio, used to label transcripts
	// that arrive asynchronously.
	participant stt.Participant
	// lastAudioAt is when audio was last sent, so latency can be reported as the delay
	// between sending audio and hearing about it.
	lastAudioAt time.Time
	// utterance counts the runs of speech seen so far, and ended marks that the current
	// one is over so the next transcript starts a new one.
	utterance int64
	ended     bool
	// hypothesis is the latest in-progress text, kept so a hangup can settle it if the
	// server never returns the final response.
	hypothesis   string
	lastLanguage string
	lastDuration float64
	// settledIndex is how many leading entries of a cumulative utterance list have already
	// been settled, so repeated definite entries are not emitted twice. settledText is the
	// last of those entries, used to tell a cumulative list from a fresh one.
	settledIndex int
	settledText  string
	// sequence numbers the audio frames; the final frame uses its negative.
	sequence int32
	started  bool
	closing  bool
	closed   bool
}

// New validates the options and returns an unstarted provider.
func New(options Options) (*STT, error) {
	keys := keypool.FromEnv(options.APIKey, apiKeyEnvVar).Pin()
	if keys.Len() == 0 {
		return nil, stack.Wrap(fmt.Errorf("bytedance: api key is required (set %s)", apiKeyEnvVar))
	}
	options.APIKey = keys.Peek()
	if options.AppKey == "" {
		options.AppKey = os.Getenv(appKeyEnvVar)
	}
	if options.Model == "" {
		options.Model = DefaultModel
	}
	rawURL := options.URL
	if rawURL == "" {
		rawURL = options.BaseURL
	}
	if rawURL == "" {
		rawURL = DefaultURL
	}
	socket, err := socketURL(rawURL)
	if err != nil {
		return nil, err
	}
	options.URL = socket
	if options.HandshakeTimeout == 0 {
		options.HandshakeTimeout = 30 * time.Second
	}
	if options.FlushTimeout == 0 {
		options.FlushTimeout = 10 * time.Second
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &STT{
		options:  options,
		keys:     keys,
		logger:   logger.With("provider", ProviderName, "model", options.Model),
		emitter:  stt.NewEmitter(64),
		finished: make(chan struct{}),
	}, nil
}

// socketURL turns an http(s) or ws(s) endpoint into the streaming socket URL, adding the
// streaming path to a bare host.
func socketURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", stack.Wrap(fmt.Errorf("bytedance: url: %w", err))
	}
	switch parsed.Scheme {
	case "https":
		parsed.Scheme = "wss"
	case "http":
		parsed.Scheme = "ws"
	case "ws", "wss":
	default:
		return "", stack.Wrap(fmt.Errorf("bytedance: url must be ws://, wss://, http:// or https://, got %s", raw))
	}
	if parsed.Host == "" {
		return "", stack.Wrap(fmt.Errorf("bytedance: url has no host: %s", raw))
	}
	if parsed.Path == "" || parsed.Path == "/" {
		parsed.Path = "/api/v3/sauc/bigmodel"
	}
	return parsed.String(), nil
}

// Start dials the socket, sends the opening request and starts reading responses. It does
// not wait for a reply before audio is sent.
func (s *STT) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.closed || s.closing {
		s.mu.Unlock()
		return stack.Wrap(errors.New("bytedance: session closed"))
	}
	if s.started {
		s.mu.Unlock()
		return stack.Wrap(errors.New("bytedance: already started"))
	}
	s.started = true
	s.mu.Unlock()

	dialer := &websocket.Dialer{HandshakeTimeout: s.options.HandshakeTimeout}
	conn, response, _, err := s.keys.Dial(ctx, dialer, func(key string) (string, http.Header) {
		header := http.Header{
			"X-Api-Access-Key":  []string{key},
			"X-Api-Resource-Id": []string{s.options.Model},
			"X-Api-Connect-Id":  []string{uuid.NewString()},
		}
		if s.options.AppKey != "" {
			header.Set("X-Api-App-Key", s.options.AppKey)
		}
		return s.options.URL, header
	})
	if err != nil {
		if response != nil {
			return stack.Wrap(fmt.Errorf("bytedance: dial: %w (http %d)", err, response.StatusCode))
		}
		return stack.Wrap(fmt.Errorf("bytedance: dial: %w", err))
	}

	if err := s.sendOpening(conn); err != nil {
		_ = conn.Close()
		return err
	}

	readDone := make(chan struct{})
	s.mu.Lock()
	if s.closed || s.closing {
		s.mu.Unlock()
		_ = conn.Close()
		return stack.Wrap(errors.New("bytedance: session closed"))
	}
	s.conn = conn
	s.readDone = readDone
	s.mu.Unlock()

	s.emitter.Send(stt.Connected{Provider: ProviderName, Model: s.options.Model, At: time.Now()})
	goroutine.Go(ctx, func() { s.readLoop(conn, readDone) })
	return nil
}

// ProcessAudio streams one chunk of audio. The participant labels any transcript that
// results from it.
func (s *STT) ProcessAudio(pcm stt.PcmData, participant stt.Participant) error {
	if err := pcm.Validate(stt.SampleRate); err != nil {
		return fmt.Errorf("bytedance: %w", err)
	}

	s.mu.Lock()
	closed, started, conn := s.closed || s.closing, s.started, s.conn
	var seq int32
	if !closed {
		s.participant = participant
		s.lastAudioAt = time.Now()
		s.sequence++
		seq = s.sequence
	}
	s.mu.Unlock()

	if closed {
		return errors.New("bytedance: session closed")
	}
	if !started || conn == nil {
		return errors.New("bytedance: not started")
	}

	if err := s.writeFrame(conn, encodeAudioFrame(pcm.Bytes(), seq, false)); err != nil {
		return fmt.Errorf("bytedance: write audio: %w", err)
	}
	return nil
}

// Events returns transcript revisions.
func (s *STT) Events() <-chan stt.Event { return s.emitter.Events() }

// Close sends the last audio marker, waits for the server to settle the tail, then tears
// the connection down.
func (s *STT) Close() error {
	s.mu.Lock()
	if s.closed || s.closing {
		s.mu.Unlock()
		return nil
	}
	s.closing = true
	conn := s.conn
	readDone := s.readDone
	owed := s.sequence > 0 || s.hypothesis != ""
	var seq int32
	if owed {
		s.sequence++
		seq = s.sequence
	}
	s.mu.Unlock()

	if conn != nil && owed {
		if err := s.writeFrame(conn, encodeAudioFrame(nil, seq, true)); err != nil {
			s.logger.Debug("final audio frame not delivered", "error", err)
		} else {
			s.flush(readDone)
		}
	}

	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}

	s.publishWhatIsLeft()
	s.emitter.Close()
	return nil
}

// flush waits for the server's final response or for the read loop to end.
func (s *STT) flush(readDone <-chan struct{}) {
	timer := time.NewTimer(s.options.FlushTimeout)
	defer timer.Stop()
	select {
	case <-s.finished:
	case <-readDone:
	case <-timer.C:
		s.logger.Debug("timed out waiting for the final transcript")
	}
}

// Provider implements stt.STT.
func (s *STT) Provider() string { return ProviderName }

// Model implements stt.STT.
func (s *STT) Model() string { return s.options.Model }

// Metering is the router's count of the audio it streams: Volcengine bills by the duration
// of audio sent, where a transcript reports only the stretch it covers.
func (s *STT) Metering() stt.Metering { return stt.MeteredByRouter }

// Client exposes the underlying WebSocket so callers can use the session directly.
func (s *STT) Client() *websocket.Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn
}

func (s *STT) sendOpening(conn *websocket.Conn) error {
	body, err := json.Marshal(clientRequest{
		Audio: audioConfig{
			Format:  "pcm",
			Codec:   "raw",
			Rate:    stt.SampleRate,
			Bits:    16,
			Channel: 1,
		},
		Request: requestConfig{
			ModelName:      s.options.Model,
			EnableITN:      true,
			EnablePunc:     true,
			ShowUtterances: true,
		},
	})
	if err != nil {
		return stack.Wrap(fmt.Errorf("bytedance: encode opening request: %w", err))
	}
	if err := s.writeFrame(conn, encodeFrame(messageFullClientRequest, flagNoSequence, nil, body)); err != nil {
		return stack.Wrap(fmt.Errorf("bytedance: send opening request: %w", err))
	}
	return nil
}

func (s *STT) writeFrame(conn *websocket.Conn, payload []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return stack.Wrap(conn.WriteMessage(websocket.BinaryMessage, payload))
}

// encodeFrame builds one protocol frame. A sequence field is written only when the flags
// carry a sequence, which matches Volcengine's own frames.
func encodeFrame(messageType, flags int, sequence *int32, payload []byte) []byte {
	out := make([]byte, 0, 8+len(payload))
	out = append(out,
		byte(protocolVersion<<4|headerSizeWords),
		byte(messageType<<4|flags),
		byte(serializationJSON<<4|compressionNone),
		0,
	)
	if sequence != nil {
		out = binary.BigEndian.AppendUint32(out, uint32(*sequence))
	}
	out = binary.BigEndian.AppendUint32(out, uint32(len(payload)))
	out = append(out, payload...)
	return out
}

// encodeAudioFrame builds an audio-only frame. The last frame carries a negative sequence
// and no payload, which is how the server is told to finish the stream.
func encodeAudioFrame(payload []byte, sequence int32, last bool) []byte {
	flags := flagPositiveSequence
	if last {
		flags = flagNegativeWithSequence
		sequence = -sequence
	}
	return encodeFrame(messageAudioOnlyRequest, flags, &sequence, payload)
}

func decodeFrame(raw []byte) (frame, error) {
	if len(raw) < 4 {
		return frame{}, errors.New("frame is shorter than its header")
	}
	version := int(raw[0] >> 4)
	headerSize := int(raw[0]&0x0f) * 4
	if version != protocolVersion {
		return frame{}, fmt.Errorf("unsupported protocol version %d", version)
	}
	if headerSize < 4 || headerSize > len(raw) {
		return frame{}, fmt.Errorf("invalid header size %d", headerSize)
	}
	messageType := int(raw[1] >> 4)
	flags := int(raw[1] & 0x0f)
	compression := int(raw[2] & 0x0f)
	offset := headerSize

	var sequence int32
	if flags&flagSequencePresent != 0 {
		if offset+4 > len(raw) {
			return frame{}, errors.New("frame is missing its sequence")
		}
		sequence = int32(binary.BigEndian.Uint32(raw[offset : offset+4]))
		offset += 4
	}
	if offset+4 > len(raw) {
		return frame{}, errors.New("frame is missing its payload length")
	}
	size := int(binary.BigEndian.Uint32(raw[offset : offset+4]))
	offset += 4
	if size < 0 || offset+size > len(raw) {
		return frame{}, fmt.Errorf("frame payload of %d bytes is out of bounds", size)
	}
	payload := raw[offset : offset+size]
	switch compression {
	case compressionNone:
	case compressionGzip:
		reader, err := gzip.NewReader(bytes.NewReader(payload))
		if err != nil {
			return frame{}, fmt.Errorf("decompress frame: %w", err)
		}
		payload, err = io.ReadAll(reader)
		closeErr := reader.Close()
		if err != nil {
			return frame{}, fmt.Errorf("decompress frame: %w", err)
		}
		if closeErr != nil {
			return frame{}, fmt.Errorf("decompress frame: %w", closeErr)
		}
	default:
		return frame{}, fmt.Errorf("unsupported compression %d", compression)
	}
	return frame{
		messageType: messageType,
		flags:       flags,
		sequence:    sequence,
		payload:     payload,
		last:        flags&flagLastPacket != 0 || sequence < 0,
	}, nil
}

// readLoop translates server frames into events until the connection ends.
func (s *STT) readLoop(conn *websocket.Conn, readDone chan struct{}) {
	defer close(readDone)
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			s.handleReadError(err)
			return
		}
		fr, err := decodeFrame(raw)
		if err != nil {
			s.logger.Debug("undecodable frame", "error", err, "payload", string(raw))
			continue
		}
		if s.handleFrame(fr) {
			return
		}
	}
}

func (s *STT) handleFrame(fr frame) (fatal bool) {
	switch fr.messageType {
	case messageFullServerResponse, messageAudioOnlyResponse:
		var message serverMessage
		if err := json.Unmarshal(fr.payload, &message); err != nil {
			s.logger.Debug("undecodable response", "error", err, "payload", string(fr.payload))
			return false
		}
		message.final = fr.last
		return s.handleMessage(message)
	case messageServerAck:
		// Acknowledgements carry no transcript.
		return false
	case messageServerError:
		s.emitter.Send(stt.Error{
			Provider: ProviderName,
			Model:    s.options.Model,
			Err:      providerfailure.Wrap(errors.New(serverErrorText(fr.payload))),
			Context:  "server",
			Fatal:    true,
		})
		s.finish()
		return true
	default:
		s.logger.Debug("unhandled frame", "type", fr.messageType)
		return false
	}
}

func (s *STT) handleReadError(err error) {
	s.mu.Lock()
	closed := s.closed || s.closing
	s.mu.Unlock()
	if closed {
		return
	}

	if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		s.emitter.Send(stt.Disconnected{
			Provider: ProviderName,
			Model:    s.options.Model,
			Clean:    true,
			At:       time.Now(),
		})
		return
	}
	s.emitter.Send(stt.Error{
		Provider: ProviderName,
		Model:    s.options.Model,
		Err:      providerfailure.Wrap(err),
		Context:  "read",
		Fatal:    true,
	})
}

// handleMessage maps a decoded server response to transcript events. It returns whether
// the session must stop reading.
func (s *STT) handleMessage(message serverMessage) (fatal bool) {
	if message.Error != nil {
		s.emitter.Send(stt.Error{
			Provider: ProviderName,
			Model:    s.options.Model,
			Err:      providerfailure.Wrap(errors.New(message.failure())),
			Context:  "server",
			Fatal:    true,
		})
		s.finish()
		return true
	}

	s.consume(message)
	if message.final {
		s.finish()
	}
	return false
}

// consume turns a response's utterances into replacement hypotheses and settled turns.
func (s *STT) consume(message serverMessage) {
	if len(message.Result.Utterances) == 0 {
		text := strings.TrimSpace(message.Result.Text)
		if text == "" {
			return
		}
		if message.final {
			s.emitFinal(text, float64(message.AudioInfo.Duration), "")
			s.endUtterance()
			return
		}
		s.emitReplacement(text, float64(message.AudioInfo.Duration), "")
		return
	}

	utterances := message.Result.Utterances
	s.mu.Lock()
	start := 0
	if s.settledIndex > 0 && s.settledIndex <= len(utterances) &&
		strings.TrimSpace(utterances[s.settledIndex-1].Text) == s.settledText {
		start = s.settledIndex
	} else {
		s.settledIndex = 0
		s.settledText = ""
	}
	s.mu.Unlock()

	var parts []string
	for i := start; i < len(utterances); i++ {
		spoken := utterances[i]
		text := strings.TrimSpace(spoken.Text)
		if spoken.Definite {
			if text != "" {
				s.emitFinal(text, utteranceDuration(spoken, message.AudioInfo.Duration), spoken.Language)
				s.endUtterance()
			}
			s.mu.Lock()
			s.settledIndex = i + 1
			s.settledText = text
			s.hypothesis = ""
			s.mu.Unlock()
			continue
		}
		if text != "" {
			parts = append(parts, text)
		}
	}

	if len(parts) == 0 {
		return
	}
	hypothesis := strings.Join(parts, " ")
	last := utterances[len(utterances)-1]
	duration := float64(message.AudioInfo.Duration)
	if duration == 0 {
		duration = utteranceDuration(last, 0)
	}
	if message.final {
		s.emitFinal(hypothesis, duration, last.Language)
		s.endUtterance()
		s.mu.Lock()
		s.settledIndex = len(utterances)
		s.hypothesis = ""
		s.mu.Unlock()
		return
	}
	s.emitReplacement(hypothesis, duration, last.Language)
}

func (s *STT) emitReplacement(text string, durationMs float64, language string) {
	if text == "" {
		return
	}
	s.mu.Lock()
	if text == s.hypothesis {
		s.mu.Unlock()
		return
	}
	s.hypothesis = text
	s.lastLanguage = language
	s.lastDuration = durationMs
	s.mu.Unlock()
	s.sendTranscript(text, stt.ModeReplacement, durationMs, language)
}

func (s *STT) emitFinal(text string, durationMs float64, language string) {
	if text == "" {
		return
	}
	s.sendTranscript(text, stt.ModeFinal, durationMs, language)
}

func (s *STT) sendTranscript(text string, mode stt.Mode, durationMs float64, language string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	participant, latencyMs := s.snapshot()
	s.emitter.Send(stt.Transcript{
		Participant:      participant,
		Mode:             mode,
		Utterance:        s.utteranceID(),
		Text:             text,
		Language:         language,
		Provider:         ProviderName,
		Model:            s.options.Model,
		ProcessingTimeMs: latencyMs,
		AudioDurationMs:  durationMs,
	})
}

// publishWhatIsLeft settles the words a hangup cut off before the server returned them.
func (s *STT) publishWhatIsLeft() {
	s.mu.Lock()
	text := s.hypothesis
	duration := s.lastDuration
	language := s.lastLanguage
	s.hypothesis = ""
	s.mu.Unlock()
	if text == "" {
		return
	}
	participant, latencyMs := s.snapshot()
	_ = s.emitter.SendWithin(stt.Transcript{
		Participant:      participant,
		Mode:             stt.ModeFinal,
		Utterance:        s.utteranceID(),
		Text:             text,
		Language:         language,
		Provider:         ProviderName,
		Model:            s.options.Model,
		ProcessingTimeMs: latencyMs,
		AudioDurationMs:  duration,
	}, closeSendWait)
	s.endUtterance()
}

func (s *STT) finish() { s.finishedOnce.Do(func() { close(s.finished) }) }

// utteranceDuration is the audio window an utterance covers. Times are in milliseconds.
func utteranceDuration(spoken utterance, fallback int64) float64 {
	if spoken.EndTime > spoken.StartTime {
		return float64(spoken.EndTime - spoken.StartTime)
	}
	if spoken.EndTime > 0 {
		return float64(spoken.EndTime)
	}
	return float64(fallback)
}

func (m serverMessage) failure() string {
	if m.Error != nil && m.Error.Message != "" {
		return m.Error.Message
	}
	return "unknown error"
}

func serverErrorText(payload []byte) string {
	var body struct {
		Error   *serverError `json:"error"`
		Message string       `json:"message"`
	}
	if json.Unmarshal(payload, &body) == nil {
		if body.Error != nil && body.Error.Message != "" {
			return body.Error.Message
		}
		if body.Message != "" {
			return body.Message
		}
	}
	if text := strings.TrimSpace(string(payload)); text != "" {
		return text
	}
	return "unknown error"
}

// endUtterance marks the current run of speech as over.
//
// The count moves on the next transcript rather than here, so a final and the hypothesis
// that opens the next turn are one boundary between utterances rather than two.
func (s *STT) endUtterance() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
}

// utteranceID numbers the run of speech the next transcript belongs to.
func (s *STT) utteranceID() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.utterance == 0 || s.ended {
		s.utterance++
		s.ended = false
	}
	return s.utterance
}

// snapshot returns the current speaker and how long ago audio was last sent.
func (s *STT) snapshot() (stt.Participant, float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var latencyMs float64
	if !s.lastAudioAt.IsZero() {
		latencyMs = float64(time.Since(s.lastAudioAt).Microseconds()) / 1000
	}
	return s.participant, latencyMs
}
