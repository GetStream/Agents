// Package qwen transcribes whole recordings through Alibaba Cloud Model Studio's
// synchronous multimodal-generation API on QwenCloud.
package qwen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// ProviderName is the stable provider name used in routing config and stats.
const ProviderName = "qwen"

// PrerecordedModel is Alibaba's batch speech-recognition model.
const PrerecordedModel = "qwen-audio-4-asr"

// apiKeyEnvVar holds the credentials when Options does not. Its keys are the same
// DashScope keys the Qwen text and speech-to-speech providers take.
const apiKeyEnvVar = "DASHSCOPE_API_KEY"

// baseURLEnvVar is the variable that moves the Qwen text models to another region's
// endpoint. QwenCloud keys belong to one region and the same host serves this API, so its
// host moves this endpoint too.
const baseURLEnvVar = "QWEN_BASE_URL"

// generationPath is the synchronous multimodal-generation path on the QwenCloud host.
const generationPath = "/api/v1/services/aigc/multimodal-generation/generation"

// DefaultGenerationURL is the Singapore (International) endpoint of the synchronous
// multimodal-generation API.
const DefaultGenerationURL = "https://ap-southeast-1.maas.qwencloudapi.com" + generationPath

// prerecordedTimeout bounds one transcription. Alibaba recommends this synchronous call
// for recordings up to five minutes; the generous timeout leaves room for a slow response.
const prerecordedTimeout = 30 * time.Minute

// PrerecordedOptions configures the batch transcriber. APIKey falls back to
// DASHSCOPE_API_KEY, and BaseURL falls back to the endpoint of the region QWEN_BASE_URL
// names.
type PrerecordedOptions struct {
	APIKey string
	// Model is the Qwen-Audio-ASR model id, defaulting to PrerecordedModel.
	Model string
	// BaseURL overrides the full generation endpoint, for a proxy or a test server.
	BaseURL string
	// HTTPClient overrides the client that sends the transcription request, for a custom
	// transport.
	HTTPClient *http.Client
	Logger     *slog.Logger
}

// Prerecorded transcribes whole recordings with a Qwen-Audio-ASR model.
type Prerecorded struct {
	options PrerecordedOptions
	client  *http.Client
	logger  *slog.Logger
}

var _ stt.Transcriber = (*Prerecorded)(nil)

// NewPrerecorded validates the options and returns a batch transcriber.
func NewPrerecorded(options PrerecordedOptions) (*Prerecorded, error) {
	keys := keypool.FromEnv(options.APIKey, apiKeyEnvVar)
	if keys.Len() == 0 {
		return nil, stack.Wrap(fmt.Errorf("qwen: api key is required (set %s)", apiKeyEnvVar))
	}
	options.APIKey = keys.Peek()
	if options.Model == "" {
		options.Model = PrerecordedModel
	}
	if options.BaseURL == "" {
		options.BaseURL = generationURLFromEnv()
	}
	if !strings.HasPrefix(options.BaseURL, "http://") && !strings.HasPrefix(options.BaseURL, "https://") {
		return nil, stack.Wrap(fmt.Errorf("qwen: url must be http:// or https://, got %s", options.BaseURL))
	}
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: prerecordedTimeout}
	}
	client = keys.WrapClient(client, keypool.Bearer)
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Prerecorded{
		options: options,
		client:  client,
		logger:  logger.With("provider", ProviderName, "model", options.Model),
	}, nil
}

// Start is what routing.Provider asks for. There is no connection to open.
func (p *Prerecorded) Start(context.Context) error { return nil }

// Close is what routing.Provider asks for.
func (p *Prerecorded) Close() error { return nil }

// Provider is the stable provider name used in stats.
func (p *Prerecorded) Provider() string { return ProviderName }

// Model is the model identifier used in stats.
func (p *Prerecorded) Model() string { return p.options.Model }

// Transcribe sends the recording and reads back the whole transcript.
func (p *Prerecorded) Transcribe(ctx context.Context, recording stt.Recording) (stt.Transcription, error) {
	if err := recording.Validate(); err != nil {
		return stt.Transcription{}, stack.Wrap(err)
	}

	request, err := p.request(ctx, recording)
	if err != nil {
		return stt.Transcription{}, stack.Wrap(err)
	}

	// A failure after the request is sent is Alibaba's, unless the router cancelled the
	// request or its time ran out.
	response, err := p.client.Do(request)
	if err != nil {
		err = fmt.Errorf("qwen: transcribe: %w", err)
		if ctx.Err() == nil {
			err = providerfailure.Wrap(err)
		}
		return stt.Transcription{}, stack.Wrap(err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		err = fmt.Errorf("qwen: read transcript: %w", err)
		if ctx.Err() == nil {
			err = providerfailure.Wrap(err)
		}
		return stt.Transcription{}, stack.Wrap(err)
	}
	if response.StatusCode != http.StatusOK {
		return stt.Transcription{}, stack.Wrap(providerfailure.Wrap(fmt.Errorf("qwen: transcribe: %s: %s",
			response.Status, strings.TrimSpace(string(body)))))
	}

	var decoded generationResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return stt.Transcription{}, stack.Wrap(providerfailure.Wrap(fmt.Errorf("qwen: decode transcript: %w", err)))
	}
	if decoded.Code != "" {
		return stt.Transcription{}, stack.Wrap(providerfailure.Wrap(fmt.Errorf("qwen: transcribe: %s: %s",
			decoded.Code, decoded.Message)))
	}
	transcription, err := decoded.transcription(recording)
	if err != nil {
		return stt.Transcription{}, stack.Wrap(err)
	}
	return transcription, nil
}

// generationURLFromEnv is the generation endpoint of the region QWEN_BASE_URL names, or
// the default one. The variable holds the text models' endpoint, such as
// https://cn-beijing.maas.qwencloudapi.com/compatible-mode/v1, and only its host is used.
func generationURLFromEnv() string {
	base := strings.TrimSpace(os.Getenv(baseURLEnvVar))
	if base == "" {
		return DefaultGenerationURL
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return DefaultGenerationURL
	}
	scheme := "https"
	if parsed.Scheme == "http" {
		scheme = "http"
	}
	return scheme + "://" + parsed.Host + generationPath
}

type generationRequest struct {
	Model string          `json:"model"`
	Input generationInput `json:"input"`
}

type generationInput struct {
	Messages []generationMessage `json:"messages"`
}

type generationMessage struct {
	Role    string              `json:"role"`
	Content []generationContent `json:"content"`
}

type generationContent struct {
	Audio string `json:"audio"`
}

// request builds the synchronous generation call. Alibaba accepts the audio as a public
// URL or a Base64 data URI, so an uploaded recording is sent inline and a link is passed
// through for Alibaba to fetch.
func (p *Prerecorded) request(ctx context.Context, recording stt.Recording) (*http.Request, error) {
	audio := recording.URL
	if audio == "" {
		audio = "data:" + audioMimeTypeForBytes(recording.Audio) + ";base64," +
			base64.StdEncoding.EncodeToString(recording.Audio)
	}
	payload, err := json.Marshal(generationRequest{
		Model: p.options.Model,
		Input: generationInput{Messages: []generationMessage{{
			Role:    "user",
			Content: []generationContent{{Audio: audio}},
		}}},
	})
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("qwen: encode request: %w", err))
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.options.BaseURL, bytes.NewReader(payload))
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("qwen: build request: %w", err))
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+p.options.APIKey)
	return request, nil
}

// generationResponse is the synchronous answer from Alibaba's multimodal-generation API.
// The transcript is the text of the assistant message; the duration fields carry what the
// call billed for the audio, so a response that reports it does not need a local guess.
type generationResponse struct {
	Output struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Role    string `json:"role"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		AudioDuration   *float64 `json:"audio_duration"`
		AudioDurationMs *int64   `json:"audio_duration_ms"`
	} `json:"output"`
	Usage struct {
		InputTokens     int64    `json:"input_tokens"`
		OutputTokens    int64    `json:"output_tokens"`
		TotalTokens     int64    `json:"total_tokens"`
		AudioDuration   *float64 `json:"audio_duration"`
		AudioDurationMs *int64   `json:"audio_duration_ms"`
		AudioSeconds    *float64 `json:"audio_seconds"`
	} `json:"usage"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

func (r generationResponse) transcription(recording stt.Recording) (stt.Transcription, error) {
	var parts []string
	for _, choice := range r.Output.Choices {
		for _, content := range choice.Message.Content {
			if text := strings.TrimSpace(content.Text); text != "" {
				parts = append(parts, text)
			}
		}
	}
	audioMs, err := r.audioDurationMs(recording)
	if err != nil {
		return stt.Transcription{}, err
	}
	return stt.Transcription{
		Text:            strings.Join(parts, " "),
		AudioDurationMs: audioMs,
	}, nil
}

// reportedDurationMs is the length of audio the vendor says it processed, from whichever
// of the usage or output fields its answer fills, and false when it names none.
func (r generationResponse) reportedDurationMs() (int64, bool) {
	switch {
	case r.Usage.AudioDurationMs != nil:
		return *r.Usage.AudioDurationMs, true
	case r.Usage.AudioSeconds != nil:
		return int64(math.Round(*r.Usage.AudioSeconds * 1000)), true
	case r.Usage.AudioDuration != nil:
		return int64(math.Round(*r.Usage.AudioDuration * 1000)), true
	case r.Output.AudioDurationMs != nil:
		return *r.Output.AudioDurationMs, true
	case r.Output.AudioDuration != nil:
		return int64(math.Round(*r.Output.AudioDuration * 1000)), true
	}
	return 0, false
}

// audioDurationMs is what the transcription is billed on, in order of trust: the duration
// the vendor reports for the audio it processed, then the length of the audio bytes we
// sent. A whole recording goes to the one vendor the recordings router chose for it and is
// not tried on another vendor afterwards, so a transcription whose duration is neither
// reported nor measurable here (a URL, or a container this package does not read) is a
// vendor failure: the job is stored failed as model_failed, rather than completed with a
// bill of zero for work that was done or an invented length for what was sent.
func (r generationResponse) audioDurationMs(recording stt.Recording) (int64, error) {
	if ms, reported := r.reportedDurationMs(); reported {
		return ms, nil
	}
	if len(recording.Audio) > 0 {
		if ms := audioDurationMs(recording.Audio); ms > 0 {
			return ms, nil
		}
	}
	return 0, providerfailure.Wrap(fmt.Errorf(
		"qwen: transcribe: the response names no audio duration and the recording cannot be measured here"))
}

// audioMimeTypeForBytes sniffs the container header of inline bytes, since a data URI
// without a MIME type may be refused.
func audioMimeTypeForBytes(audio []byte) string {
	switch {
	case len(audio) >= 12 && bytes.Equal(audio[:4], []byte("RIFF")) && bytes.Equal(audio[8:12], []byte("WAVE")):
		return "audio/wav"
	case len(audio) >= 4 && bytes.Equal(audio[:4], []byte("fLaC")):
		return "audio/flac"
	case len(audio) >= 4 && bytes.Equal(audio[:4], []byte("OggS")):
		return "audio/ogg"
	case len(audio) >= 3 && bytes.Equal(audio[:3], []byte("ID3")),
		len(audio) >= 2 && audio[0] == 0xff && audio[1]&0xe0 == 0xe0:
		return "audio/mpeg"
	case len(audio) >= 4 && bytes.Equal(audio[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return "audio/webm"
	case len(audio) >= 8 && bytes.Equal(audio[4:8], []byte("ftyp")):
		return "audio/mp4"
	default:
		return "audio/wav"
	}
}
