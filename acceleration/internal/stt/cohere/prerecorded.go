// Package cohere transcribes whole recordings through Cohere's audio transcriptions
// endpoint.
package cohere

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/egress"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// ProviderName is the stable provider name used in stats.
const ProviderName = "cohere"

// PrerecordedModel is Cohere's small open-weights transcription model.
const PrerecordedModel = "cohere-transcribe-2.0-nano"

// apiKeyEnvVar is the variable the API key is read from.
const apiKeyEnvVar = "COHERE_API_KEY"

const (
	// DefaultTranscriptionsURL is the audio transcriptions endpoint Cohere's own SDKs call.
	DefaultTranscriptionsURL = "https://api.cohere.com/v2/audio/transcriptions"
	// prerecordedTimeout bounds one transcription. Cohere transcribes far faster than real
	// time, but a long recording is still minutes of request, so this matches the other
	// batch providers' timeout.
	prerecordedTimeout = 30 * time.Minute
	// defaultMaxRecordingBytes bounds a recording fetched from a URL, so a caller's link
	// cannot make the router hold an unbounded file in memory.
	defaultMaxRecordingBytes int64 = 512 << 20
)

// PrerecordedOptions configures the batch transcriber. APIKey falls back to
// COHERE_API_KEY.
type PrerecordedOptions struct {
	APIKey string
	// Model is the Cohere transcription model id, defaulting to PrerecordedModel.
	Model string
	// BaseURL overrides the transcriptions endpoint, for a proxy or a test server.
	BaseURL string
	// HTTPClient overrides the client that sends the transcription request, for a custom
	// transport.
	HTTPClient *http.Client
	// FetchClient fetches a recording given by URL. A nil client dials public addresses
	// only, since the URL is the caller's.
	FetchClient *http.Client
	Logger      *slog.Logger
}

// Prerecorded transcribes whole recordings through Cohere's audio transcriptions
// endpoint.
type Prerecorded struct {
	options     PrerecordedOptions
	client      *http.Client
	fetchClient *http.Client
	maxBytes    int64
	logger      *slog.Logger
}

var _ stt.Transcriber = (*Prerecorded)(nil)

// NewPrerecorded validates the options and returns a batch transcriber.
func NewPrerecorded(options PrerecordedOptions) (*Prerecorded, error) {
	keys := keypool.FromEnv(options.APIKey, apiKeyEnvVar)
	if keys.Len() == 0 {
		return nil, stack.Wrap(fmt.Errorf("cohere: api key is required (set %s)", apiKeyEnvVar))
	}
	options.APIKey = keys.Peek()
	if options.Model == "" {
		options.Model = PrerecordedModel
	}
	if options.BaseURL == "" {
		options.BaseURL = DefaultTranscriptionsURL
	}
	if !strings.HasPrefix(options.BaseURL, "http://") && !strings.HasPrefix(options.BaseURL, "https://") {
		return nil, stack.Wrap(fmt.Errorf("cohere: url must be http:// or https://, got %s", options.BaseURL))
	}
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: prerecordedTimeout}
	}
	client = keys.WrapClient(client, keypool.Bearer)
	fetch := options.FetchClient
	if fetch == nil {
		fetch = egress.NewClient(prerecordedTimeout, nil)
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Prerecorded{
		options:     options,
		client:      client,
		fetchClient: fetch,
		maxBytes:    defaultMaxRecordingBytes,
		logger:      logger.With("provider", ProviderName, "model", options.Model),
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

	// A failure after the request is sent is Cohere's, unless the router cancelled the
	// request or its time ran out.
	response, err := p.client.Do(request)
	if err != nil {
		err = fmt.Errorf("cohere: transcribe: %w", err)
		if ctx.Err() == nil {
			err = providerfailure.Wrap(err)
		}
		return stt.Transcription{}, stack.Wrap(err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		err = fmt.Errorf("cohere: read transcript: %w", err)
		if ctx.Err() == nil {
			err = providerfailure.Wrap(err)
		}
		return stt.Transcription{}, stack.Wrap(err)
	}
	if response.StatusCode != http.StatusOK {
		return stt.Transcription{}, stack.Wrap(providerfailure.Wrap(fmt.Errorf("cohere: transcribe: %s: %s",
			response.Status, strings.TrimSpace(string(body)))))
	}

	var decoded transcriptResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return stt.Transcription{}, stack.Wrap(providerfailure.Wrap(fmt.Errorf("cohere: decode transcript: %w", err)))
	}
	return decoded.transcription(), nil
}

// formField is one multipart text field of the upload.
type formField struct {
	name  string
	value string
}

// request builds the multipart upload. Cohere takes the audio as a file rather than a URL,
// so a recording given by URL is fetched first.
func (p *Prerecorded) request(ctx context.Context, recording stt.Recording) (*http.Request, error) {
	audio := recording.Audio
	if len(audio) == 0 {
		fetched, err := p.fetch(ctx, recording.URL)
		if err != nil {
			// The URL is the caller's, so a fetch that fails is their request to fix:
			// mark it as a refusal so the API answers invalid_request naming the reason
			// instead of an internal error.
			return nil, routing.Refused(err)
		}
		audio = fetched
	}

	fields := []formField{
		{"model", p.options.Model},
		{"language", languageFor(recording.Languages)},
		// verbose_json is the only response format that reports the audio's duration, which
		// is what a transcription is billed on, and it is also what carries word timings.
		{"response_format", "verbose_json"},
	}
	if recording.Words {
		fields = append(fields, formField{"timestamp_granularities[]", "word"})
	}
	// Cohere keeps filler words only when asked in so many words.
	if recording.FillerWords {
		fields = append(fields, formField{"transcript_mode", "verbatim"})
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range fields {
		if err := writer.WriteField(field.name, field.value); err != nil {
			return nil, stack.Wrap(fmt.Errorf("cohere: write %s field: %w", field.name, err))
		}
	}
	part, err := writer.CreateFormFile("file", audioFilename(audio))
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("cohere: write audio part: %w", err))
	}
	if _, err := part.Write(audio); err != nil {
		return nil, stack.Wrap(fmt.Errorf("cohere: write audio bytes: %w", err))
	}
	if err := writer.Close(); err != nil {
		return nil, stack.Wrap(fmt.Errorf("cohere: finish multipart body: %w", err))
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.options.BaseURL, &body)
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("cohere: build request: %w", err))
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Authorization", "Bearer "+p.options.APIKey)
	return request, nil
}

// languageFor is the single language Cohere takes: the one the recording named, or auto for
// the model to work the language out, which is what a recording with no language or with
// several hints asks for.
func languageFor(languages []string) string {
	if len(languages) == 1 {
		return strings.ToLower(strings.TrimSpace(languages[0]))
	}
	return "auto"
}

// fetch downloads a recording the caller gave by URL. The failure of a URL to answer is the
// caller's, not Cohere's, so it is not marked as a provider failure: the next provider
// would fail to read the same URL too.
func (p *Prerecorded) fetch(ctx context.Context, source string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("cohere: recording url: %w", err))
	}
	response, err := p.fetchClient.Do(request)
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("cohere: fetch recording: %w", err))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, stack.Wrap(fmt.Errorf("cohere: fetch recording: %s", response.Status))
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, p.maxBytes+1))
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("cohere: read recording: %w", err))
	}
	if int64(len(data)) > p.maxBytes {
		return nil, stack.Wrap(fmt.Errorf("cohere: recording is larger than %d MB", p.maxBytes>>20))
	}
	return data, nil
}

// audioFilename picks a filename whose extension matches the container header of audio, so
// the service does not rely on a mismatched extension when decoding the upload.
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

// transcriptResponse is the verbose_json answer: the transcript, the audio's duration in
// seconds, the language the request named, and word timings when they were asked for.
type transcriptResponse struct {
	Text     string  `json:"text"`
	Duration float64 `json:"duration"`
	Language string  `json:"language"`
	Words    []struct {
		Word  string  `json:"word"`
		Start float64 `json:"start"`
		End   float64 `json:"end"`
	} `json:"words"`
}

func (r transcriptResponse) transcription() stt.Transcription {
	transcription := stt.Transcription{
		Text:            r.Text,
		AudioDurationMs: int64(math.Round(r.Duration * 1000)),
	}
	// The verbose answer echoes the language the request named, so auto is no language
	// anybody spoke and leaves the field empty.
	if language := strings.TrimSpace(r.Language); !strings.EqualFold(language, "auto") {
		transcription.Language = language
	}
	for _, word := range r.Words {
		transcription.Words = append(transcription.Words, stt.Word{
			Text:    word.Word,
			StartMs: int64(math.Round(word.Start * 1000)),
			EndMs:   int64(math.Round(word.End * 1000)),
		})
	}
	// A response that has word timings but no duration still bills on the words' end time,
	// since a zero duration would bill nothing for work that was done.
	if transcription.AudioDurationMs == 0 && len(transcription.Words) > 0 {
		transcription.AudioDurationMs = transcription.Words[len(transcription.Words)-1].EndMs
	}
	return transcription
}
