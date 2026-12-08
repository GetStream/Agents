package microsoft

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// PrerecordedModel is Microsoft's batch fast-transcription model.
const PrerecordedModel = "MAI-Transcribe-2.5"

// speechEndpointEnvVar overrides AZURE_MAI_ENDPOINT when Fast Transcription lives on a
// separate Speech resource host (e.g. https://<resource>.cognitiveservices.azure.com).
const speechEndpointEnvVar = "AZURE_MAI_SPEECH_ENDPOINT"

const (
	prerecordedPath       = "/speechtotext/transcriptions:transcribe"
	prerecordedAPIVersion = "2025-10-15"
	// prerecordedTimeout bounds one transcription. MAI-Transcribe-2.5 handles up to 2 hours
	// of audio per request, so this matches Deepgram's batch timeout.
	prerecordedTimeout = 30 * time.Minute
)

// PrerecordedOptions configures the batch transcriber. APIKey falls back to
// AZURE_MAI_API_KEY, and Endpoint falls back to AZURE_MAI_SPEECH_ENDPOINT then
// AZURE_MAI_ENDPOINT.
type PrerecordedOptions struct {
	// APIKey is sent as the Ocp-Apim-Subscription-Key header.
	APIKey string
	// Endpoint is the resource root, such as https://<resource>.cognitiveservices.azure.com
	// or https://<resource>.services.ai.azure.com.
	Endpoint string
	// Model is the MAI-Transcribe model id, defaulting to MAI-Transcribe-2.5.
	Model  string
	Logger *slog.Logger
}

// Prerecorded transcribes whole recordings through Azure Speech's Fast Transcription API
// using Microsoft's MAI-Transcribe models.
type Prerecorded struct {
	options  PrerecordedOptions
	endpoint string
	client   *http.Client
	logger   *slog.Logger
}

var _ stt.Transcriber = (*Prerecorded)(nil)

// NewPrerecorded validates the options and returns a batch transcriber.
func NewPrerecorded(options PrerecordedOptions) (*Prerecorded, error) {
	keys := keypool.FromEnv(options.APIKey, apiKeyEnvVar)
	if keys.Len() == 0 {
		return nil, stack.Wrap(fmt.Errorf("microsoft: api key is required (set %s)", apiKeyEnvVar))
	}
	options.APIKey = keys.Peek()
	if options.Endpoint == "" {
		options.Endpoint = os.Getenv(speechEndpointEnvVar)
	}
	if options.Endpoint == "" {
		options.Endpoint = os.Getenv(endpointEnvVar)
	}
	if options.Endpoint == "" {
		return nil, stack.Wrap(fmt.Errorf("microsoft: endpoint is required (set %s)", endpointEnvVar))
	}
	endpoint, err := transcribeURL(options.Endpoint)
	if err != nil {
		return nil, err
	}
	if options.Model == "" {
		options.Model = PrerecordedModel
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &Prerecorded{
		options:  options,
		endpoint: endpoint,
		client:   keys.WrapClient(&http.Client{Timeout: prerecordedTimeout}, keypool.Header("Ocp-Apim-Subscription-Key", "")),
		logger:   logger.With("provider", ProviderName, "model", options.Model),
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

	// A failure after the request is sent is Azure's, unless the router cancelled the request
	// or its time ran out.
	response, err := p.client.Do(request)
	if err != nil {
		err = fmt.Errorf("microsoft: transcribe: %w", err)
		if ctx.Err() == nil {
			err = providerfailure.Wrap(err)
		}
		return stt.Transcription{}, stack.Wrap(err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		err = fmt.Errorf("microsoft: read transcript: %w", err)
		if ctx.Err() == nil {
			err = providerfailure.Wrap(err)
		}
		return stt.Transcription{}, stack.Wrap(err)
	}
	if response.StatusCode != http.StatusOK {
		return stt.Transcription{}, stack.Wrap(providerfailure.Wrap(fmt.Errorf("microsoft: transcribe: %s: %s",
			response.Status, strings.TrimSpace(string(body)))))
	}

	var decoded prerecordedResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return stt.Transcription{}, stack.Wrap(providerfailure.Wrap(fmt.Errorf("microsoft: decode transcript: %w", err)))
	}
	return decoded.transcription(), nil
}

// transcribeURL is the Fast Transcription URL under an https or http resource root.
func transcribeURL(endpoint string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return "", stack.Wrap(fmt.Errorf("microsoft: endpoint: %w", err))
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", stack.Wrap(fmt.Errorf("microsoft: endpoint must be an https:// resource root, got %s", endpoint))
	}
	if parsed.Host == "" || strings.Trim(parsed.Path, "/") != "" || parsed.RawQuery != "" {
		return "", stack.Wrap(fmt.Errorf("microsoft: endpoint must be a resource root such as https://<resource>.cognitiveservices.azure.com, got %s", endpoint))
	}
	parsed.Path = prerecordedPath
	parsed.RawQuery = url.Values{"api-version": []string{prerecordedAPIVersion}}.Encode()
	return parsed.String(), nil
}

type transcribeDefinition struct {
	AudioURL     string              `json:"audioUrl,omitempty"`
	Locales      []string            `json:"locales,omitempty"`
	EnhancedMode enhancedModeOptions `json:"enhancedMode"`
	Diarization  *diarizationOptions `json:"diarization,omitempty"`
	PhraseList   *phraseListOptions  `json:"phraseList,omitempty"`
}

type enhancedModeOptions struct {
	Enabled      bool              `json:"enabled"`
	Model        string            `json:"model"`
	ModelOptions *maiModelOptions  `json:"modelOptions,omitempty"`
}

type maiModelOptions struct {
	Timestamps      string `json:"timestamps,omitempty"`
	TranscribeStyle string `json:"transcribeStyle,omitempty"`
}

type diarizationOptions struct {
	Enabled bool `json:"enabled"`
}

type phraseListOptions struct {
	Phrases []string `json:"phrases"`
}

// definition maps a recording's options into Azure Fast Transcription's definition JSON.
func (p *Prerecorded) definition(recording stt.Recording) transcribeDefinition {
	def := transcribeDefinition{
		AudioURL: recording.URL,
		EnhancedMode: enhancedModeOptions{
			Enabled: true,
			Model:   p.options.Model,
		},
	}
	// MAI-Transcribe accepts at most one locale in locales; omitting it lets the model
	// identify any of its 65 languages automatically.
	if len(recording.Languages) == 1 {
		def.Locales = []string{recording.Languages[0]}
	}
	if recording.Diarize {
		def.Diarization = &diarizationOptions{Enabled: true}
	}
	if recording.Words || recording.FillerWords {
		opts := &maiModelOptions{}
		if recording.Words {
			opts.Timestamps = "word"
		}
		if recording.FillerWords {
			opts.TranscribeStyle = "verbatim"
		}
		def.EnhancedMode.ModelOptions = opts
	}
	if terms := stt.CleanKeyterms(recording.Keyterms); len(terms) > 0 {
		def.PhraseList = &phraseListOptions{Phrases: terms}
	}
	return def
}

// request builds the multipart/form-data Fast Transcription POST request.
func (p *Prerecorded) request(ctx context.Context, recording stt.Recording) (*http.Request, error) {
	encoded, err := json.Marshal(p.definition(recording))
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("microsoft: encode definition: %w", err))
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if len(recording.Audio) > 0 {
		part, err := writer.CreateFormFile("audio", audioFilename(recording.Audio))
		if err != nil {
			return nil, stack.Wrap(fmt.Errorf("microsoft: write audio part: %w", err))
		}
		if _, err := part.Write(recording.Audio); err != nil {
			return nil, stack.Wrap(fmt.Errorf("microsoft: write audio bytes: %w", err))
		}
	}
	if err := writer.WriteField("definition", string(encoded)); err != nil {
		return nil, stack.Wrap(fmt.Errorf("microsoft: write definition part: %w", err))
	}
	if err := writer.Close(); err != nil {
		return nil, stack.Wrap(fmt.Errorf("microsoft: finish multipart body: %w", err))
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, &body)
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("microsoft: build request: %w", err))
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Ocp-Apim-Subscription-Key", p.options.APIKey)
	return request, nil
}

// audioFilename picks a filename whose extension matches the container header of audio, so
// the Speech endpoint does not rely on a mismatched extension when decoding inline bytes.
func audioFilename(audio []byte) string {
	switch {
	case len(audio) >= 12 && bytes.Equal(audio[:4], []byte("RIFF")) && bytes.Equal(audio[8:12], []byte("WAVE")):
		return "audio.wav"
	case len(audio) >= 4 && bytes.Equal(audio[:4], []byte("fLaC")):
		return "audio.flac"
	case len(audio) >= 4 && bytes.Equal(audio[:4], []byte("OggS")):
		return "audio.ogg"
	case len(audio) >= 3 && bytes.Equal(audio[:3], []byte("ID3")),
		len(audio) >= 2 && audio[0] == 0xff && audio[1]&0xe0 == 0xe0:
		return "audio.mp3"
	case len(audio) >= 4 && bytes.Equal(audio[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return "audio.webm"
	case len(audio) >= 8 && bytes.Equal(audio[4:8], []byte("ftyp")):
		return "audio.m4a"
	default:
		return "audio.wav"
	}
}

type prerecordedResponse struct {
	DurationMilliseconds int64 `json:"durationMilliseconds"`
	CombinedPhrases      []struct {
		Channel int    `json:"channel"`
		Text    string `json:"text"`
	} `json:"combinedPhrases"`
	Phrases []struct {
		Channel              int     `json:"channel"`
		Speaker              *int    `json:"speaker"`
		OffsetMilliseconds   int64   `json:"offsetMilliseconds"`
		DurationMilliseconds int64   `json:"durationMilliseconds"`
		Text                 string  `json:"text"`
		Locale               string  `json:"locale"`
		Confidence           float64 `json:"confidence"`
		Words                []struct {
			Text                 string `json:"text"`
			OffsetMilliseconds   int64  `json:"offsetMilliseconds"`
			DurationMilliseconds int64  `json:"durationMilliseconds"`
		} `json:"words"`
	} `json:"phrases"`
}

func (r prerecordedResponse) transcription() stt.Transcription {
	transcription := stt.Transcription{
		AudioDurationMs: r.DurationMilliseconds,
	}

	var combined []string
	for _, entry := range r.CombinedPhrases {
		if text := strings.TrimSpace(entry.Text); text != "" {
			combined = append(combined, text)
		}
	}
	if len(combined) > 0 {
		transcription.Text = strings.Join(combined, " ")
	} else {
		var parts []string
		for _, phrase := range r.Phrases {
			if text := strings.TrimSpace(phrase.Text); text != "" {
				parts = append(parts, text)
			}
		}
		transcription.Text = strings.Join(parts, " ")
	}

	seen := map[string]struct{}{}
	for _, phrase := range r.Phrases {
		if transcription.Language == "" && phrase.Locale != "" {
			transcription.Language = phrase.Locale
		}
		speaker := ""
		if phrase.Speaker != nil {
			speaker = "speaker_" + strconv.Itoa(*phrase.Speaker)
			if _, known := seen[speaker]; !known {
				seen[speaker] = struct{}{}
				transcription.Speakers = append(transcription.Speakers, speaker)
			}
		}
		for _, word := range phrase.Words {
			transcription.Words = append(transcription.Words, stt.Word{
				Text:       word.Text,
				StartMs:    word.OffsetMilliseconds,
				EndMs:      word.OffsetMilliseconds + word.DurationMilliseconds,
				Confidence: phrase.Confidence,
				Speaker:    speaker,
			})
		}
	}
	return transcription
}
