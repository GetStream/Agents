// Package mistral implements the tts.TTS contract against Mistral's text-to-speech
// endpoint.
//
// The endpoint takes one whole utterance per request and streams raw PCM back in the
// response body, so the provider buffers partial text until the utterance is final and then
// emits the audio as it arrives.
package mistral

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// ProviderName is the stable name used in routing config and stats.
const ProviderName = "mistral"

// DefaultModel is the model id the router asks Mistral for.
const DefaultModel = "voxtral-mini-tts-3-1"

// DefaultSampleRate is the rate raw PCM is read at.
// TODO(verify): the offline launch facts do not settle the model's PCM sample rate or
// response format; confirm them against Mistral's docs before live traffic.
const DefaultSampleRate = 24_000

// apiKeyEnvVar holds the credentials when Options does not.
const apiKeyEnvVar = "MISTRAL_API_KEY"

// defaultBaseURL is Mistral's API, versioned like the other Mistral packages.
const defaultBaseURL = "https://api.mistral.ai/v1"

// responseFormat asks for raw 16-bit PCM rather than a container.
const responseFormat = "pcm"

// chunkBytes is how much audio is emitted at a time: about 85 ms at 24 kHz, small enough
// that playback starts promptly and large enough not to flood the event channel.
const chunkBytes = 4096

// errorBodyLimit caps the provider's refusal text passed to the caller.
const errorBodyLimit = 2048

// Options configures the provider. APIKey falls back to MISTRAL_API_KEY.
type Options struct {
	APIKey string
	Model  string
	// Voice is a Mistral voice id. Empty leaves the voice to the model.
	Voice string
	// Language is the code to speak in, such as en. Empty lets the model infer it.
	Language string
	// BaseURL overrides the endpoint, for a proxy or a test server.
	BaseURL string
	// Timeout bounds one synthesis, including reading the audio back.
	Timeout time.Duration
	// HTTPClient overrides the client, for a custom transport.
	HTTPClient *http.Client
	Logger     *slog.Logger
}

// speechRequest is the JSON body of POST /v1/audio/speech.
// TODO(verify): the offline launch facts do not settle the endpoint path or field names;
// confirm this request shape against Mistral's docs before live traffic.
type speechRequest struct {
	Model          string `json:"model"`
	Input          string `json:"input"`
	Voice          string `json:"voice,omitempty"`
	Language       string `json:"language,omitempty"`
	ResponseFormat string `json:"response_format"`
}

// pending is an utterance being assembled from deltas. The tracker is created on the
// first delta so the reported latency covers the wait the caller actually experienced,
// not just the request this provider eventually makes.
type pending struct {
	tracker *tts.Synthesis
	text    strings.Builder
}

// TTS is a Mistral text-to-speech session.
type TTS struct {
	options Options
	logger  *slog.Logger
	client  *http.Client
	emitter *tts.Emitter

	mu sync.Mutex
	// pending holds utterances still being assembled from deltas.
	pending map[string]*pending
	// inFlight cancels syntheses that are being generated, which is how barge-in works.
	inFlight map[string]context.CancelFunc
	ctx      context.Context
	cancel   context.CancelFunc
	// running counts syntheses in flight so Close can wait for them.
	running  sync.WaitGroup
	started  bool
	shutdown bool
}

// New validates the options and returns an unstarted provider.
func New(options Options) (*TTS, error) {
	keys := keypool.FromEnv(options.APIKey, apiKeyEnvVar)
	if keys.Len() == 0 {
		return nil, stack.Wrap(errors.New("mistral: api key is required (set " + apiKeyEnvVar + ")"))
	}
	options.APIKey = keys.Peek()
	if options.Model == "" {
		options.Model = DefaultModel
	}
	if options.BaseURL == "" {
		options.BaseURL = defaultBaseURL
	}
	if options.Timeout == 0 {
		options.Timeout = 60 * time.Second
	}
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	client = keys.WrapClient(client, keypool.Bearer)
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &TTS{
		options:  options,
		logger:   logger.With("provider", ProviderName, "model", options.Model),
		client:   client,
		emitter:  tts.NewEmitter(64),
		pending:  map[string]*pending{},
		inFlight: map[string]context.CancelFunc{},
	}, nil
}

// Start prepares the session. There is no connection to open, so this only fixes the
// lifetime that syntheses run within.
func (t *TTS) Start(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.started {
		return stack.Wrap(errors.New("mistral: already started"))
	}
	t.started = true
	t.ctx, t.cancel = context.WithCancel(context.WithoutCancel(ctx))

	t.emitter.Send(tts.Connected{Provider: ProviderName, Model: t.options.Model, At: time.Now()})
	return nil
}

// Synthesize buffers text and, once the utterance is final, sends it to Mistral. Audio is
// emitted as the response arrives.
func (t *TTS) Synthesize(request tts.Request) error {
	synthesis, text, ready, err := t.accumulate(request)
	if err != nil {
		return err
	}
	if !ready {
		return nil
	}

	t.emitter.Send(tts.SynthesisStarted{
		SynthesisID: synthesis.ID,
		Provider:    ProviderName,
		Model:       t.options.Model,
		Voice:       t.voiceFor(request),
		At:          time.Now(),
	})

	ctx, cancel := context.WithTimeout(t.ctx, t.options.Timeout)
	t.mu.Lock()
	t.inFlight[synthesis.ID] = cancel
	t.mu.Unlock()

	t.running.Add(1)
	goroutine.Go(ctx, func() {
		defer t.running.Done()
		defer cancel()
		t.synthesize(ctx, synthesis, text, request)
	})
	return nil
}

// Interrupt cancels every synthesis in flight, which drops the response mid-stream and
// stops any further audio reaching the caller.
func (t *TTS) Interrupt() error {
	t.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(t.inFlight))
	for _, cancel := range t.inFlight {
		cancels = append(cancels, cancel)
	}
	// Text buffered for utterances that were never finished is no longer wanted.
	clear(t.pending)
	t.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
	return nil
}

// Events returns audio and synthesis boundaries.
func (t *TTS) Events() <-chan tts.Event { return t.emitter.Events() }

// Close cancels anything in flight and waits for it to report, so no synthesis goes
// unaccounted for.
func (t *TTS) Close() error {
	t.mu.Lock()
	if t.shutdown {
		t.mu.Unlock()
		return nil
	}
	t.shutdown = true
	cancel := t.cancel
	t.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	t.running.Wait()

	t.emitter.Send(tts.Disconnected{
		Provider: ProviderName,
		Model:    t.options.Model,
		Clean:    true,
		At:       time.Now(),
	})
	t.emitter.Close()
	return nil
}

// Provider implements tts.TTS.
func (t *TTS) Provider() string { return ProviderName }

// Model implements tts.TTS.
func (t *TTS) Model() string { return t.options.Model }

// Voice is the session's voice, or empty when the model chooses one.
func (t *TTS) Voice() string { return t.options.Voice }

// Streaming reports false: the model takes a whole utterance per request, so a caller
// must send complete sentences rather than deltas.
func (t *TTS) Streaming() bool { return false }

// Performs reports false: the voice reads bracketed directions out rather than acting them.
func (t *TTS) Performs() bool { return false }

// Prompt reports nothing: there is no direction this voice is asked to act.
func (t *TTS) Prompt() string { return "" }

// SampleRate is the rate the audio comes back at.
func (t *TTS) SampleRate() int { return DefaultSampleRate }

// Client exposes the HTTP client so callers can call endpoints this provider does not wrap.
func (t *TTS) Client() *http.Client { return t.client }

// accumulate adds a delta to its utterance and reports whether the utterance is ready to
// be synthesised.
func (t *TTS) accumulate(request tts.Request) (*tts.Synthesis, string, bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.shutdown {
		return nil, "", false, stack.Wrap(errors.New("mistral: session closed"))
	}
	if !t.started {
		return nil, "", false, stack.Wrap(errors.New("mistral: not started"))
	}
	// A partial with no id could not be matched to its continuation, so it is a caller
	// error rather than something to silently drop.
	if !request.Final && request.ID == "" {
		return nil, "", false, stack.Wrap(errors.New("mistral: a partial request needs an id"))
	}

	current := t.pending[request.ID]
	if current == nil {
		current = &pending{tracker: tts.NewSynthesis(request.ID)}
		t.pending[request.ID] = current
	}
	current.text.WriteString(request.Text)

	if !request.Final {
		return current.tracker, "", false, nil
	}

	text := strings.TrimSpace(current.text.String())
	delete(t.pending, request.ID)
	if text == "" {
		return nil, "", false, stack.Wrap(errors.New("mistral: nothing to say"))
	}

	current.tracker.AddText(text)
	return current.tracker, text, true, nil
}

// synthesize performs one request and streams its audio out.
func (t *TTS) synthesize(
	ctx context.Context,
	synthesis *tts.Synthesis,
	text string,
	request tts.Request,
) {
	defer func() {
		t.mu.Lock()
		delete(t.inFlight, synthesis.ID)
		t.mu.Unlock()
	}()

	response, err := t.post(ctx, text, request)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			t.emitter.Send(synthesis.Complete(ProviderName, t.options.Model, true))
			return
		}
		t.fail(synthesis, err, "request")
		return
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, errorBodyLimit))
		t.fail(synthesis, providerfailure.Wrap(fmt.Errorf("http %d: %s", response.StatusCode, strings.TrimSpace(string(body)))), "request")
		return
	}

	interrupted := t.stream(synthesis, response.Body)
	t.emitter.Send(synthesis.Complete(ProviderName, t.options.Model, interrupted))
}

// stream reads PCM from the response and emits it in chunks, reporting whether it was cut
// short. A read can end mid-sample, so a stray odd byte is carried to the next chunk.
func (t *TTS) stream(synthesis *tts.Synthesis, body io.Reader) bool {
	buffer := make([]byte, chunkBytes)
	var carry []byte

	for {
		read, err := body.Read(buffer)
		if read > 0 {
			block := append(carry, buffer[:read]...)
			if odd := len(block) % 2; odd != 0 {
				carry = append([]byte(nil), block[len(block)-1:]...)
				block = block[:len(block)-1]
			} else {
				carry = nil
			}
			if len(block) > 0 {
				t.emitter.Send(synthesis.Chunk(audio.FromBytes(block, DefaultSampleRate, 1)))
			}
		}

		if err != nil {
			if errors.Is(err, io.EOF) {
				return false
			}
			// A cancelled context is barge-in or teardown, not a provider failure. A deadline
			// is the synthesis's Timeout running out on a provider that stopped sending.
			if errors.Is(err, context.Canceled) {
				return true
			}
			t.emitter.Send(tts.Error{
				Provider:    ProviderName,
				Model:       t.options.Model,
				SynthesisID: synthesis.ID,
				Err:         providerfailure.Wrap(fmt.Errorf("mistral: %w", err)),
				Context:     "audio",
			})
			return true
		}
	}
}

func (t *TTS) post(ctx context.Context, text string, request tts.Request) (*http.Response, error) {
	payload, err := json.Marshal(speechRequest{
		Model:          t.options.Model,
		Input:          text,
		Voice:          t.voiceFor(request),
		Language:       t.languageFor(request),
		ResponseFormat: responseFormat,
	})
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}

	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint(), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+t.options.APIKey)
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Accept", "audio/pcm")

	response, err := t.client.Do(httpRequest)
	// A request that the router cancelled or that ran out of time is not Mistral's failure.
	if err != nil && ctx.Err() == nil {
		return nil, providerfailure.Wrap(err)
	}
	return response, err
}

// endpoint builds the speech path, leaving out a second /v1 when the base URL already ends
// with it.
func (t *TTS) endpoint() string {
	base := strings.TrimSuffix(t.options.BaseURL, "/")
	if strings.HasSuffix(base, "/v1") {
		return base + "/audio/speech"
	}
	return base + "/v1/audio/speech"
}

// voiceFor lets a request override the session's voice, which Mistral allows because each
// synthesis is its own request.
func (t *TTS) voiceFor(request tts.Request) string {
	if request.Voice != "" {
		return request.Voice
	}
	return t.options.Voice
}

// languageFor lets a request override the session's language, for the same reason.
func (t *TTS) languageFor(request tts.Request) string {
	if request.Language != "" {
		return request.Language
	}
	return t.options.Language
}

func (t *TTS) fail(synthesis *tts.Synthesis, err error, context string) {
	t.emitter.Send(tts.Error{
		Provider:    ProviderName,
		Model:       t.options.Model,
		SynthesisID: synthesis.ID,
		Err:         fmt.Errorf("mistral: %w", err),
		Context:     context,
	})
	t.emitter.Send(synthesis.Complete(ProviderName, t.options.Model, true))
}
