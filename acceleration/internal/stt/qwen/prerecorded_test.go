package qwen

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

type capturedRequest struct {
	method        string
	path          string
	authorization string
	contentType   string
	body          []byte
}

type QwenPrerecordedSuite struct {
	suite.Suite

	server *httptest.Server

	mu       sync.Mutex
	status   int
	response []byte
	last     *capturedRequest
}

func TestQwenPrerecordedSuite(t *testing.T) {
	suite.Run(t, new(QwenPrerecordedSuite))
}

func (s *QwenPrerecordedSuite) SetupSuite() {
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		capture := &capturedRequest{
			method:        r.Method,
			path:          r.URL.Path,
			authorization: r.Header.Get("Authorization"),
			contentType:   r.Header.Get("Content-Type"),
			body:          body,
		}

		s.mu.Lock()
		s.last = capture
		status := s.status
		response := s.response
		s.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(response)
	}))
}

func (s *QwenPrerecordedSuite) SetupTest() {
	s.T().Setenv(apiKeyEnvVar, "")
	s.T().Setenv(baseURLEnvVar, "")

	s.mu.Lock()
	s.status = http.StatusOK
	s.response = []byte(`{
		"output": {
			"choices": [{
				"finish_reason": "stop",
				"message": {
					"role": "assistant",
					"content": [{"text": "Good afternoon. Hi there."}]
				}
			}]
		},
		"usage": {
			"input_tokens": 1200,
			"output_tokens": 12,
			"total_tokens": 1212,
			"audio_duration": 4.32
		},
		"request_id": "req-1"
	}`)
	s.last = nil
	s.mu.Unlock()
}

func (s *QwenPrerecordedSuite) newPrerecorded(options PrerecordedOptions) *Prerecorded {
	if options.APIKey == "" {
		options.APIKey = "test-key"
	}
	if options.BaseURL == "" {
		options.BaseURL = s.server.URL + generationPath
	}
	provider, err := NewPrerecorded(options)
	s.Require().NoError(err)
	return provider
}

func (s *QwenPrerecordedSuite) lastRequest() *capturedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func (s *QwenPrerecordedSuite) setResponse(status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
	s.response = []byte(body)
}

func (s *QwenPrerecordedSuite) TestNewPrerecordedRequiresAnAPIKey() {
	_, err := NewPrerecorded(PrerecordedOptions{})
	s.ErrorContains(err, "qwen: api key is required (set DASHSCOPE_API_KEY)")
}

func (s *QwenPrerecordedSuite) TestNewPrerecordedFallsBackToTheEnvironment() {
	s.T().Setenv(apiKeyEnvVar, "env-key")

	provider, err := NewPrerecorded(PrerecordedOptions{})
	s.Require().NoError(err)
	s.Equal("env-key", provider.options.APIKey)
	s.Equal(PrerecordedModel, provider.Model())
	s.Equal(ProviderName, provider.Provider())
	s.Equal(DefaultGenerationURL, provider.options.BaseURL)
}

func (s *QwenPrerecordedSuite) TestEndpointFollowsTheRegionOfQWEN_BASE_URL() {
	s.T().Setenv(baseURLEnvVar, "https://cn-beijing.maas.qwencloudapi.com/compatible-mode/v1")

	provider, err := NewPrerecorded(PrerecordedOptions{APIKey: "k"})
	s.Require().NoError(err)
	s.Equal("https://cn-beijing.maas.qwencloudapi.com/api/v1/services/aigc/multimodal-generation/generation",
		provider.options.BaseURL)
}

func (s *QwenPrerecordedSuite) TestNewPrerecordedRefusesAURLWithoutAScheme() {
	_, err := NewPrerecorded(PrerecordedOptions{APIKey: "k", BaseURL: "ap-southeast-1.maas.qwencloudapi.com"})
	s.ErrorContains(err, "qwen: url must be http:// or https://")
}

func (s *QwenPrerecordedSuite) TestInlineAudioIsSentAsADataURIAndTheTranscriptIsReadBack() {
	provider := s.newPrerecorded(PrerecordedOptions{})
	mp3 := []byte("ID3\x04\x00fake-mp3-audio")

	transcription, err := provider.Transcribe(s.T().Context(), stt.Recording{Audio: mp3})
	s.Require().NoError(err)

	request := s.lastRequest()
	s.Require().NotNil(request)
	s.Equal(http.MethodPost, request.method)
	s.Equal(generationPath, request.path)
	s.True(strings.HasPrefix(request.authorization, "Bearer "))
	s.Contains(request.authorization, "test-key")
	s.Equal("application/json", request.contentType)

	var payload struct {
		Model string `json:"model"`
		Input struct {
			Messages []struct {
				Role    string `json:"role"`
				Content []struct {
					Audio string `json:"audio"`
				} `json:"content"`
			} `json:"messages"`
		} `json:"input"`
	}
	s.Require().NoError(json.Unmarshal(request.body, &payload))
	s.Equal(PrerecordedModel, payload.Model)
	s.Require().Len(payload.Input.Messages, 1)
	s.Equal("user", payload.Input.Messages[0].Role)
	s.Require().Len(payload.Input.Messages[0].Content, 1)
	s.Equal("data:audio/mpeg;base64,"+
		"SUQzBABmYWtlLW1wMy1hdWRpbw==", payload.Input.Messages[0].Content[0].Audio)

	s.Equal("Good afternoon. Hi there.", transcription.Text)
	s.Equal(int64(4320), transcription.AudioDurationMs)
}

func (s *QwenPrerecordedSuite) TestAudioURLIsPassedThroughForAlibabaToFetch() {
	provider := s.newPrerecorded(PrerecordedOptions{})

	_, err := provider.Transcribe(s.T().Context(), stt.Recording{URL: "https://example.com/call.wav?sig=1"})
	s.Require().NoError(err)

	var payload struct {
		Input struct {
			Messages []struct {
				Content []struct {
					Audio string `json:"audio"`
				} `json:"content"`
			} `json:"messages"`
		} `json:"input"`
	}
	s.Require().NoError(json.Unmarshal(s.lastRequest().body, &payload))
	s.Equal("https://example.com/call.wav?sig=1", payload.Input.Messages[0].Content[0].Audio)
}

func (s *QwenPrerecordedSuite) TestDurationFallsBackToTheInlineAudioWhenTheResponseOmitsIt() {
	s.setResponse(http.StatusOK, `{
		"output": {"choices": [{"message": {"role": "assistant", "content": [{"text": "Yes."}]}}]},
		"usage": {"input_tokens": 20, "output_tokens": 1, "total_tokens": 21}
	}`)

	provider := s.newPrerecorded(PrerecordedOptions{})
	transcription, err := provider.Transcribe(s.T().Context(), stt.Recording{Audio: wav(500)})
	s.Require().NoError(err)
	s.Equal("Yes.", transcription.Text)
	s.Equal(int64(500), transcription.AudioDurationMs)
}

func (s *QwenPrerecordedSuite) TestAnMP3DurationIsMeasuredFromItsFrames() {
	s.setResponse(http.StatusOK, `{
		"output": {"choices": [{"message": {"role": "assistant", "content": [{"text": "Hello."}]}}]},
		"usage": {"input_tokens": 20, "output_tokens": 1, "total_tokens": 21}
	}`)

	provider := s.newPrerecorded(PrerecordedOptions{})
	transcription, err := provider.Transcribe(s.T().Context(), stt.Recording{Audio: mp3Frames(10)})
	s.Require().NoError(err)
	s.Equal(int64(261), transcription.AudioDurationMs)
}

func (s *QwenPrerecordedSuite) TestADurationInUsageIsUsedBeforeMeasuringTheBytes() {
	s.Equal(int64(4320), s.billedDuration(`{"usage": {"audio_duration": 4.32}}`))
}

func (s *QwenPrerecordedSuite) TestADurationInUsageMillisecondsIsUsedBeforeMeasuringTheBytes() {
	s.Equal(int64(4320), s.billedDuration(`{"usage": {"audio_duration_ms": 4320}}`))
}

func (s *QwenPrerecordedSuite) TestADurationInUsageSecondsIsUsedBeforeMeasuringTheBytes() {
	s.Equal(int64(4320), s.billedDuration(`{"usage": {"audio_seconds": 4.32}}`))
}

func (s *QwenPrerecordedSuite) TestADurationInOutputIsUsedBeforeMeasuringTheBytes() {
	s.Equal(int64(4320), s.billedDuration(`{"output": {"audio_duration": 4.32}}`))
}

func (s *QwenPrerecordedSuite) TestADurationInOutputMillisecondsIsUsedBeforeMeasuringTheBytes() {
	s.Equal(int64(4320), s.billedDuration(`{"output": {"audio_duration_ms": 4320}}`))
}

// billedDuration is what the response bills for a 500 ms inline WAV, so anything other
// than 500 proves the response's own duration was used.
func (s *QwenPrerecordedSuite) billedDuration(body string) int64 {
	var decoded generationResponse
	s.Require().NoError(json.Unmarshal([]byte(body), &decoded))
	ms, err := decoded.audioDurationMs(stt.Recording{Audio: wav(500)})
	s.Require().NoError(err)
	return ms
}

func (s *QwenPrerecordedSuite) TestAResponseWithNoDurationForAURLRecordingIsAVendorFailure() {
	s.setResponse(http.StatusOK, `{
		"output": {"choices": [{"message": {"role": "assistant", "content": [{"text": "Yes."}]}}]},
		"usage": {"input_tokens": 20, "output_tokens": 1, "total_tokens": 21}
	}`)

	provider := s.newPrerecorded(PrerecordedOptions{})
	_, err := provider.Transcribe(s.T().Context(), stt.Recording{URL: "https://example.com/call.wav"})
	s.ErrorContains(err, "qwen: transcribe: the response names no audio duration")
	_, vendor := errors.AsType[*providerfailure.Error](err)
	s.True(vendor, "the error is %v", err)
}

func (s *QwenPrerecordedSuite) TestAnInlineContainerThatCannotBeMeasuredIsNotBilledAtAMadeUpLength() {
	s.setResponse(http.StatusOK, `{
		"output": {"choices": [{"message": {"role": "assistant", "content": [{"text": "Yes."}]}}]},
		"usage": {"input_tokens": 20, "output_tokens": 1, "total_tokens": 21}
	}`)
	// MPEG frames inside a FLAC header: an ungated MP3 scan finds frames in the audio and
	// bills a length the caller never sent.
	flac := append([]byte("fLaC"), mp3Frames(10)...)

	provider := s.newPrerecorded(PrerecordedOptions{})
	_, err := provider.Transcribe(s.T().Context(), stt.Recording{Audio: flac})
	s.ErrorContains(err, "qwen: transcribe: the response names no audio duration")
	_, vendor := errors.AsType[*providerfailure.Error](err)
	s.True(vendor, "the error is %v", err)
}

func (s *QwenPrerecordedSuite) TestOnlyWAVAndMP3BytesAreMeasured() {
	s.Equal(int64(500), audioDurationMs(wav(500)))
	s.Equal(int64(261), audioDurationMs(mp3Frames(10)))
	s.Zero(audioDurationMs(append([]byte("fLaC"), mp3Frames(10)...)), "a FLAC's audio is not MP3 frames")
	s.Zero(audioDurationMs([]byte("OggS")), "an Ogg file has no duration this package reads")
	s.Zero(audioDurationMs([]byte("garbage")), "unknown bytes are not a WAV")
}

func (s *QwenPrerecordedSuite) TestAnErrorCodeInA200ResponseIsAVendorFailure() {
	s.setResponse(http.StatusOK, `{"code":"InvalidParameter","message":"audio is too long","request_id":"r1"}`)

	_, err := s.newPrerecorded(PrerecordedOptions{}).Transcribe(s.T().Context(), stt.Recording{Audio: []byte("fLaCdata")})
	s.ErrorContains(err, "InvalidParameter")
	s.ErrorContains(err, "audio is too long")
	_, vendor := errors.AsType[*providerfailure.Error](err)
	s.True(vendor, "the error is %v", err)
}

func (s *QwenPrerecordedSuite) TestNon200ResponseReturnsAnErrorWithStatusAndBody() {
	s.setResponse(http.StatusBadRequest, `{"code":"InvalidRequest","message":"unsupported model"}`)

	_, err := s.newPrerecorded(PrerecordedOptions{}).Transcribe(s.T().Context(), stt.Recording{Audio: []byte("fLaCdata")})
	s.ErrorContains(err, "400 Bad Request")
	s.ErrorContains(err, "unsupported model")
}

func (s *QwenPrerecordedSuite) TestARefusalOfAlibabaIsAFailureOfTheVendor() {
	s.setResponse(http.StatusInternalServerError, `{"code":"InternalServerError","message":"internal"}`)

	_, err := s.newPrerecorded(PrerecordedOptions{}).Transcribe(s.T().Context(), stt.Recording{Audio: []byte("fLaCdata")})
	_, vendor := errors.AsType[*providerfailure.Error](err)
	s.True(vendor, "the error is %v", err)
}

func (s *QwenPrerecordedSuite) TestInvalidRecordingIsRefusedBeforeDialing() {
	_, err := s.newPrerecorded(PrerecordedOptions{}).Transcribe(s.T().Context(), stt.Recording{})
	s.ErrorContains(err, "source must have url or audio")
	s.Nil(s.lastRequest())
}

// wav builds a mono 16-bit PCM WAV of the given duration at 16 kHz.
func wav(durationMs int) []byte {
	const sampleRate = 16000
	dataSize := sampleRate * 2 * durationMs / 1000
	out := make([]byte, 44+dataSize)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+dataSize))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1)
	binary.LittleEndian.PutUint16(out[22:24], 1)
	binary.LittleEndian.PutUint32(out[24:28], sampleRate)
	binary.LittleEndian.PutUint32(out[28:32], sampleRate*2)
	binary.LittleEndian.PutUint16(out[32:34], 2)
	binary.LittleEndian.PutUint16(out[34:36], 16)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(dataSize))
	return out
}

// mp3Frames builds count MPEG 1 Layer III frames at 128 kbps and 44.1 kHz.
func mp3Frames(count int) []byte {
	frame := make([]byte, 417)
	frame[0] = 0xff
	frame[1] = 0xfb // MPEG 1, Layer III, no CRC
	frame[2] = 0x90 // 128 kbps, 44.1 kHz, no padding
	frame[3] = 0x00
	return repeat(frame, count)
}

func repeat(frame []byte, count int) []byte {
	out := make([]byte, 0, len(frame)*count)
	for range count {
		out = append(out, frame...)
	}
	return out
}
