//go:build integration

package qwen

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/testaudio"
	_ "github.com/GetStream/Vision-Agents/acceleration/internal/testenv"
)

// PrerecordedIntegrationSuite exercises qwen-audio-4-asr against Alibaba's multimodal
// generation endpoint.
type PrerecordedIntegrationSuite struct {
	suite.Suite

	audio    []byte
	expected string
}

func TestPrerecordedIntegrationSuite(t *testing.T) {
	suite.Run(t, new(PrerecordedIntegrationSuite))
}

func (s *PrerecordedIntegrationSuite) SetupSuite() {
	if os.Getenv(apiKeyEnvVar) == "" {
		s.T().Skipf("%s not set", apiKeyEnvVar)
	}

	path, err := testaudio.Asset("mia.mp3")
	s.Require().NoError(err)
	audio, err := os.ReadFile(path)
	s.Require().NoError(err)
	s.audio = audio

	expected, err := testaudio.Reference("mia.mp3")
	s.Require().NoError(err)
	s.expected = expected
}

func (s *PrerecordedIntegrationSuite) transcribe(recording stt.Recording) stt.Transcription {
	transcriber, err := NewPrerecorded(PrerecordedOptions{})
	s.Require().NoError(err)

	recording.Audio = s.audio
	transcription, err := transcriber.Transcribe(s.T().Context(), recording)
	s.Require().NoError(err)
	return transcription
}

func (s *PrerecordedIntegrationSuite) TestTranscribesARecordingAccuratelyAndReportsDuration() {
	transcription := s.transcribe(stt.Recording{})

	s.GreaterOrEqual(testaudio.Accuracy(s.expected, transcription.Text), 0.9)
	s.Positive(transcription.AudioDurationMs, "billing depends on the reported audio duration")
}

// TestTheResponseNamesTheAudioDuration reads the answer itself, which the unit tests
// stubbing the API cannot: only a live call says whether Alibaba reports the duration it
// processed. A recording sent as a URL is never measured on our side, so its bill depends
// entirely on one of the response's duration fields being filled.
func (s *PrerecordedIntegrationSuite) TestTheResponseNamesTheAudioDuration() {
	transcriber, err := NewPrerecorded(PrerecordedOptions{})
	s.Require().NoError(err)

	request, err := transcriber.request(s.T().Context(), stt.Recording{Audio: s.audio})
	s.Require().NoError(err)
	response, err := transcriber.client.Do(request)
	s.Require().NoError(err)
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, response.StatusCode, string(body))

	var decoded generationResponse
	s.Require().NoError(json.Unmarshal(body, &decoded))
	durationMs, reported := decoded.reportedDurationMs()
	s.True(reported, "the answer names no audio duration, so a URL recording would fail: %s", body)
	s.Positive(durationMs)
}
