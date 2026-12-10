// Package gnani streams call audio to Gnani's Prisma speech-to-text models.
package gnani

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

const (
	ProviderName   = "gnani"
	DefaultModel   = "prisma-v3.0"
	previousModel  = "prisma-v2.5"
	defaultBaseURL = "https://api.vachana.ai"
	frameBytes     = 1024 // Prisma takes exactly 512 mono PCM16 samples in each frame.
	ioTimeout      = 10 * time.Second
)

type Options struct {
	APIKey         string
	Model          string
	BaseURL        string
	DetectLanguage bool
	LanguageHints  []string
}

type STT struct {
	keys     *keypool.Pool
	model    string
	url      string
	language string
	emitter  *stt.Emitter

	// mu also serialises the socket's writes and the partial PCM frame they share.
	mu          sync.Mutex
	conn        *websocket.Conn
	started     bool
	closed      bool
	participant stt.Participant
	frame       [frameBytes]byte
	used        int
	// Prisma acknowledges a commit only if it finds speech. When it has reported a
	// speech_start, its transcript must be delivered before Close tears down the socket.
	unsettled chan struct{}
	segments  int
	commits   int
	newSpeech bool
	readDone  chan struct{}
}

func New(opts Options) (*STT, error) {
	keys := keypool.FromEnv(opts.APIKey, "GNANI_API_KEY").Pin()
	if keys.Len() == 0 {
		return nil, stack.Wrap(errors.New("gnani: api key is required (set GNANI_API_KEY)"))
	}
	if opts.Model == "" {
		opts.Model = DefaultModel
	}
	if opts.BaseURL == "" {
		opts.BaseURL = defaultBaseURL
	}
	endpoint, err := url.Parse(opts.BaseURL)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return nil, stack.Wrap(errors.New("gnani: base URL must be an HTTP or HTTPS endpoint"))
	}
	endpoint.Scheme = "ws" + strings.TrimPrefix(endpoint.Scheme, "http")
	endpoint = endpoint.JoinPath("stt/v3/stream")
	limit, language := 4, "en-IN"
	switch opts.Model {
	case DefaultModel:
		if opts.DetectLanguage {
			language = "indic-auto"
		}
	case previousModel:
		if opts.DetectLanguage {
			return nil, stack.Wrap(errors.New("gnani: prisma-v2.5 requires one language"))
		}
		limit = 1
	default:
		return nil, stack.Wrap(fmt.Errorf("gnani: unknown Prisma model %q", opts.Model))
	}
	if len(opts.LanguageHints) > limit {
		return nil, stack.Wrap(fmt.Errorf("gnani: %s accepts at most %d language hints", opts.Model, limit))
	}
	if len(opts.LanguageHints) != 0 {
		codes := make([]string, 0, len(opts.LanguageHints))
		for _, hint := range opts.LanguageHints {
			base := strings.TrimSuffix(strings.ToLower(hint), "-in")
			if !slices.Contains([]string{"bn", "en", "gu", "hi", "kn", "ml", "mr", "pa", "ta", "te"}, base) {
				return nil, stack.Wrap(fmt.Errorf("gnani: unsupported Prisma language %q", hint))
			}
			codes = append(codes, base+"-IN")
		}
		language = strings.Join(codes, ",")
	}
	return &STT{keys: keys, model: opts.Model, url: endpoint.String(), language: language,
		emitter: stt.NewEmitter(64), readDone: make(chan struct{})}, nil
}

func (s *STT) Provider() string         { return ProviderName }
func (s *STT) Model() string            { return s.model }
func (s *STT) Events() <-chan stt.Event { return s.emitter.Events() }

type message struct {
	Type       string  `json:"type"`
	Message    string  `json:"message"`
	Text       string  `json:"text"`
	Language   string  `json:"detected_language_code"`
	Segment    int64   `json:"segment_index"`
	DurationMs float64 `json:"audio_duration_ms"`
	LatencyMs  float64 `json:"latency"`
}

func (s *STT) Start(ctx context.Context) (startErr error) {
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return stack.Wrap(errors.New("gnani: session already started or closed"))
	}
	s.started = true
	s.mu.Unlock()

	conn, response, _, err := s.keys.Dial(ctx, &websocket.Dialer{HandshakeTimeout: ioTimeout}, func(key string) (string, http.Header) {
		return s.url, http.Header{
			"X-Api-Key-Id": {key}, "Model": {s.model}, "Language_code": {s.language}, "X-Sample-Rate": {"16000"},
		}
	})
	if err != nil {
		if response != nil {
			return stack.Wrap(fmt.Errorf("gnani: dial: %w (HTTP %d)", err, response.StatusCode))
		}
		return stack.Wrap(fmt.Errorf("gnani: dial: %w", err))
	}
	conn.SetReadLimit(1 << 20)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	// Cancel an in-flight read, including one waiting for the initial acknowledgement.
	defer func() {
		if startErr != nil {
			stop()
			_ = conn.Close()
		}
	}()
	if err := conn.SetReadDeadline(time.Now().Add(ioTimeout)); err != nil {
		return stack.Wrap(err)
	}
	var hello message
	if err := conn.ReadJSON(&hello); err != nil {
		return stack.Wrap(fmt.Errorf("gnani: read handshake: %w", err))
	}
	if hello.Type != "connected" {
		return stack.Wrap(fmt.Errorf("gnani: session refused: %s (%s)", hello.Message, hello.Type))
	}
	if err := conn.SetReadDeadline(time.Time{}); err != nil {
		return stack.Wrap(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.closed {
		return stack.Wrap(errors.New("gnani: session closed during handshake"))
	}
	s.conn = conn
	s.emitter.Send(stt.Connected{Provider: ProviderName, Model: s.model, At: time.Now()})
	goroutine.Go(ctx, func() {
		defer stop()
		s.read(ctx, conn)
	})
	return nil
}

func (s *STT) ProcessAudio(pcm stt.PcmData, participant stt.Participant) error {
	if err := pcm.Validate(stt.SampleRate); err != nil {
		return stack.Wrap(fmt.Errorf("gnani: %w", err))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil || s.closed {
		return stack.Wrap(errors.New("gnani: session is not open"))
	}
	s.participant = participant
	// Close can race the server's first speech_start across the network.
	if audio.Audible(pcm.Samples) {
		s.newSpeech = true
		if s.unsettled == nil {
			s.unsettled = make(chan struct{})
		}
	}
	for data := pcm.Bytes(); len(data) > 0; {
		n := copy(s.frame[s.used:], data)
		s.used += n
		data = data[n:]
		if s.used == frameBytes {
			if err := s.write(websocket.BinaryMessage, s.frame[:]); err != nil {
				return err
			}
			s.used = 0
		}
	}
	return nil
}

// Finalize ends the current utterance. The server continues to accept the next one's audio.
func (s *STT) Finalize() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil || s.closed {
		return stack.Wrap(errors.New("gnani: session is not open"))
	}
	return s.commit()
}

// commit pads just the last frame so the final samples reach Prisma before the commit.
func (s *STT) commit() error {
	if s.used > 0 {
		clear(s.frame[s.used:])
		if err := s.write(websocket.BinaryMessage, s.frame[:]); err != nil {
			return err
		}
		s.used = 0
	}
	if err := s.write(websocket.TextMessage, []byte(`{"type":"commit"}`)); err != nil {
		return err
	}
	if s.newSpeech {
		s.commits++
		s.newSpeech = false
	}
	return nil
}

func (s *STT) write(kind int, data []byte) error {
	if err := s.conn.SetWriteDeadline(time.Now().Add(ioTimeout)); err != nil {
		return stack.Wrap(err)
	}
	return providerfailure.Wrap(stack.Wrap(s.conn.WriteMessage(kind, data)))
}

func (s *STT) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	conn := s.conn
	var err error
	if conn != nil {
		err = s.commit()
	}
	unsettled := s.unsettled
	s.mu.Unlock()
	if conn != nil {
		if unsettled != nil && err == nil {
			select {
			case <-unsettled:
			case <-s.readDone:
			case <-time.After(ioTimeout):
			}
		}
		_ = conn.Close()
	}
	s.emitter.Close()
	return err
}

func (s *STT) read(ctx context.Context, conn *websocket.Conn) {
	defer close(s.readDone)
	for {
		var msg message
		if err := conn.ReadJSON(&msg); err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if !closed && ctx.Err() == nil {
				s.emitter.Send(stt.Error{Provider: ProviderName, Model: s.model, Context: "read", Fatal: true, Err: providerfailure.Wrap(stack.Wrap(err))})
			}
			return
		}
		s.handle(msg)
	}
}

func (s *STT) handle(msg message) {
	switch msg.Type {
	case "speech_start":
		s.mu.Lock()
		s.segments++
		if s.unsettled == nil {
			s.unsettled = make(chan struct{})
		}
		s.mu.Unlock()
	case "transcript":
		s.mu.Lock()
		participant := s.participant
		s.mu.Unlock()
		s.emitter.Send(stt.Transcript{Provider: ProviderName, Model: s.model, Participant: participant,
			Mode: stt.ModeFinal, Text: msg.Text, Utterance: msg.Segment, Language: msg.Language,
			AudioDurationMs: msg.DurationMs, ProcessingTimeMs: msg.LatencyMs})
		s.settled()
	case "error":
		// Per-utterance errors do not close a healthy session. A subsequent socket
		// closure is fatal and lets the router fail over.
		s.emitter.Send(stt.Error{Provider: ProviderName, Model: s.model, Context: "transcribe", Err: providerfailure.Wrap(stack.Wrap(errors.New(msg.Message)))})
		s.settled()
	}
}

func (s *STT) settled() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.segments > 0 {
		s.segments--
	}
	// A caller may commit the next utterance before the first transcript arrives.
	if s.commits > 0 {
		s.commits--
	} else {
		s.newSpeech = false
	}
	if s.unsettled != nil && s.segments == 0 && s.commits == 0 && !s.newSpeech {
		close(s.unsettled)
		s.unsettled = nil
	}
}
