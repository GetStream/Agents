//go:build integration

package cohere

import (
	"os"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/testaudio"
	_ "github.com/GetStream/Vision-Agents/acceleration/internal/testenv"
)

// PrerecordedIntegrationSuite exercises cohere-transcribe-2.0-nano against Cohere's audio
// transcriptions endpoint.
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

func (s *PrerecordedIntegrationSuite) TestReturnsWordTimingsWhenRequested() {
	transcription := s.transcribe(stt.Recording{Words: true})

	s.GreaterOrEqual(testaudio.Accuracy(s.expected, transcription.Text), 0.9)
	s.Require().NotEmpty(transcription.Words)
	var prev int64
	for _, word := range transcription.Words {
		s.NotEmpty(word.Text)
		s.LessOrEqual(prev, word.StartMs)
		s.LessOrEqual(word.StartMs, word.EndMs)
		prev = word.StartMs
	}
}

func (s *PrerecordedIntegrationSuite) TestKeepsFillerWordsWhenAVerbatimTranscriptIsAskedFor() {
	transcription := s.transcribe(stt.Recording{FillerWords: true})

	s.GreaterOrEqual(testaudio.Accuracy(s.expected, transcription.Text), 0.9)
}
