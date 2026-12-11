// Package gnani streams Timbre speech from Gnani's text-to-speech SSE endpoint.
package gnani

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/openai/openai-go/v3/packages/ssestream"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

const (
	ProviderName  = "gnani"
	timbre25      = "timbre-v2.5"
	timbre30      = "timbre-v3.0"
	sampleRate    = 24_000
	maxCharacters = 2048
	// An unfinished sentence holds text, and a completed request can still be waiting for its listener.
	maxUtterances = 32
)

var ErrRefused = errors.New("gnani: unsupported setting")

type Options struct {
	APIKey, BaseURL        string
	Model, Voice, Language string
	Speed                  *float64
}

type audioConfig struct {
	Container  string `json:"container"`
	SampleRate int    `json:"sample_rate"`
}

type streamRequest struct {
	Model       string      `json:"model"`
	Voice       string      `json:"voice"`
	Language    string      `json:"language"`
	Speed       *float64    `json:"speed,omitempty"`
	Text        string      `json:"text"`
	AudioConfig audioConfig `json:"audio_config"`
}

type utterance struct {
	*tts.Synthesis
	text       strings.Builder
	characters int
	language   string
	cancel     context.CancelFunc
}

type TTS struct {
	options Options
	client  *http.Client
	emitter *tts.Emitter

	mu     sync.Mutex
	ctx    context.Context
	closed bool
	active map[string]*utterance
	// outstanding includes cancelled workers until their completion is delivered.
	outstanding int
	workers     sync.WaitGroup
}

func New(opts Options) (*TTS, error) {
	keys := keypool.FromEnv(opts.APIKey, "GNANI_API_KEY")
	if keys.Len() == 0 {
		return nil, stack.Wrap(errors.New("gnani: api key is required (set GNANI_API_KEY)"))
	}
	opts.APIKey = keys.Peek()
	if opts.BaseURL == "" {
		opts.BaseURL = "https://api.vachana.ai"
	}
	if opts.Model == "" {
		opts.Model = timbre30
	}
	switch opts.Model {
	case timbre30:
		if opts.Voice == "" {
			opts.Voice = "Shivani"
		}
		if opts.Speed != nil && *opts.Speed != 0.8 && *opts.Speed != 1 && *opts.Speed != 1.2 {
			return nil, stack.Wrap(fmt.Errorf("%w: %s speed must be 0.8, 1 or 1.2", ErrRefused, opts.Model))
		}
	case timbre25:
		if opts.Voice == "" {
			opts.Voice = "Nalini"
		}
		if opts.Speed != nil && !(*opts.Speed >= 0.85 && *opts.Speed <= 1.15) {
			return nil, stack.Wrap(fmt.Errorf("%w: %s speed must be between 0.85 and 1.15", ErrRefused, opts.Model))
		}
	default:
		return nil, stack.Wrap(fmt.Errorf("%w: unknown model %q", ErrRefused, opts.Model))
	}
	language, err := languageCode(opts.Model, opts.Language)
	if err != nil {
		return nil, err
	}
	opts.Language = language
	// Go forwards custom authentication headers across redirects. Only the configured
	// endpoint may receive the Gnani key.
	client := keys.WrapClient(&http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, keypool.Header("X-API-Key-ID", ""))
	return &TTS{options: opts, client: client, emitter: tts.NewEmitter(64), active: make(map[string]*utterance)}, nil
}

func languageCode(model, language string) (string, error) {
	language = strings.ToLower(language)
	if language == "" || language == "auto" {
		return "auto", nil
	}
	if language == "hi-en" && model == timbre25 {
		return language, nil
	}
	switch code := strings.TrimSuffix(language, "-in"); code {
	case "bn", "en", "gu", "hi", "kn", "ml", "mr", "pa", "ta", "te":
		return code + "-IN", nil
	}
	return "", stack.Wrap(fmt.Errorf("%w: %s does not support language %q", ErrRefused, model, language))
}

func (p *TTS) Start(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.ctx != nil {
		return stack.Wrap(errors.New("gnani: session cannot be started twice or after close"))
	}
	p.ctx = context.WithoutCancel(ctx)
	p.emitter.Send(tts.Connected{Provider: ProviderName, Model: p.Model(), At: time.Now()})
	return nil
}

func (p *TTS) Synthesize(request tts.Request) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.ctx == nil {
		return stack.Wrap(errors.New("gnani: session is not open"))
	}
	if request.ID == "" {
		if !request.Final {
			return stack.Wrap(errors.New("gnani: partial text needs a synthesis id"))
		}
		request.ID = tts.NewSynthesisID()
	}
	u, exists := p.active[request.ID]
	if !exists {
		if p.outstanding >= maxUtterances {
			return stack.Wrap(errors.New("gnani: too many unfinished utterances"))
		}
		u = &utterance{Synthesis: tts.NewSynthesis(request.ID), language: p.options.Language}
	} else if u.cancel != nil {
		return stack.Wrap(tts.ErrIDSpoken)
	}
	n := utf8.RuneCountInString(request.Text)
	if u.characters+n > maxCharacters {
		return stack.Wrap(fmt.Errorf("gnani: an utterance exceeds %d characters", maxCharacters))
	}
	if request.Final && strings.TrimSpace(u.text.String()) == "" && strings.TrimSpace(request.Text) == "" {
		return stack.Wrap(errors.New("gnani: text is empty"))
	}
	if request.Language != "" {
		language, err := languageCode(p.Model(), request.Language)
		if err != nil {
			return err
		}
		u.language = language
	}
	u.text.WriteString(request.Text)
	u.characters += n
	if !exists {
		p.outstanding++
		p.active[request.ID] = u
	}
	if request.Final {
		ctx, cancel := context.WithTimeout(p.ctx, time.Minute)
		u.cancel = cancel
		p.workers.Add(1)
		goroutine.Go(ctx, func() {
			defer p.workers.Done()
			defer cancel()
			p.speak(ctx, u)
		})
	}
	return nil
}

func (p *TTS) speak(ctx context.Context, u *utterance) {
	p.emitter.Send(tts.SynthesisStarted{SynthesisID: u.ID, Provider: ProviderName, Model: p.Model(), Voice: p.Voice(), At: time.Now()})
	err := p.stream(ctx, u)
	if err != nil && !errors.Is(err, context.Canceled) {
		p.emitter.Send(tts.Error{SynthesisID: u.ID, Provider: ProviderName, Model: p.Model(), Err: err, Context: "synthesis"})
	}

	p.mu.Lock()
	if p.active[u.ID] == u {
		delete(p.active, u.ID)
	}
	p.mu.Unlock()
	p.emitter.Send(u.Complete(ProviderName, p.Model(), err != nil))
	p.mu.Lock()
	p.outstanding--
	p.mu.Unlock()
}

func (p *TTS) stream(ctx context.Context, u *utterance) error {
	body, err := json.Marshal(streamRequest{Model: p.Model(), Voice: p.Voice(), Language: u.language,
		Speed: p.options.Speed, Text: u.text.String(), AudioConfig: audioConfig{Container: "raw", SampleRate: sampleRate}})
	if err != nil {
		return stack.Wrap(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.options.BaseURL, "/")+"/api/v1/tts/sse", bytes.NewReader(body))
	if err != nil {
		return stack.Wrap(err)
	}
	req.Header.Set("X-API-Key-ID", p.options.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	res, err := p.client.Do(req)
	if err != nil {
		return stack.Wrap(providerfailure.Wrap(err))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return stack.Wrap(providerfailure.Wrap(fmt.Errorf("gnani: synthesis returned HTTP %d", res.StatusCode)))
	}
	u.AddText(u.text.String())
	decoder := ssestream.NewDecoder(res)
	var tail []byte
	heard := false
	for decoder.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		event := decoder.Event()
		switch event.Type {
		case "chunk", "complete":
			var chunk struct {
				Audio []byte `json:"audio"`
				Final bool   `json:"is_final"`
			}
			if err := json.Unmarshal(event.Data, &chunk); err != nil {
				return stack.Wrap(providerfailure.Wrap(err))
			}
			// A fragment may end between the two bytes of a PCM sample.
			pcm := chunk.Audio
			if len(tail) > 0 {
				pcm = append(tail, pcm...)
			}
			n := len(pcm) &^ 1
			tail = pcm[n:]
			if n > 0 {
				heard = true
				p.emitter.Send(u.Chunk(audio.FromBytes(pcm[:n], sampleRate, 1)))
			}
			if chunk.Final {
				if !heard || len(tail) != 0 {
					return stack.Wrap(providerfailure.Wrap(io.ErrUnexpectedEOF))
				}
				return nil
			}
		case "error":
			return stack.Wrap(providerfailure.Wrap(errors.New("gnani: synthesis failed during streaming")))
		}
	}
	if err := decoder.Err(); err != nil {
		return stack.Wrap(providerfailure.Wrap(err))
	}
	return stack.Wrap(providerfailure.Wrap(io.ErrUnexpectedEOF))
}

func (p *TTS) interrupt() {
	for id, u := range p.active {
		if u.cancel != nil {
			u.cancel()
		} else {
			p.outstanding--
		}
		delete(p.active, id)
	}
}

func (p *TTS) Interrupt() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.interrupt()
	return nil
}

func (p *TTS) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.interrupt()
	p.mu.Unlock()

	// A caller that stopped consuming audio can leave a worker blocked in Send.
	// Let the remaining completions drain, then release the worker on shutdown.
	deadline := time.AfterFunc(time.Second, p.emitter.Close)
	defer deadline.Stop()
	p.workers.Wait()
	p.emitter.Send(tts.Disconnected{Provider: ProviderName, Model: p.Model(), Clean: true, At: time.Now()})
	p.emitter.Close()
	return nil
}

func (p *TTS) Events() <-chan tts.Event { return p.emitter.Events() }
func (p *TTS) Provider() string         { return ProviderName }
func (p *TTS) Model() string            { return p.options.Model }
func (p *TTS) Voice() string            { return p.options.Voice }
func (p *TTS) Client() *http.Client     { return p.client }
func (p *TTS) SampleRate() int          { return sampleRate }

// Timbre accepts one complete sentence per request and streams the resulting audio.
func (p *TTS) Streaming() bool { return false }

// Timbre v3's audio tags use angle brackets. Neither model acts the router's bracketed directions.
func (p *TTS) Performs() bool { return false }
func (p *TTS) Prompt() string { return "" }
