package gnani

import (
	_ "embed"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

//go:embed testdata/transcript.json
var transcriptJSON []byte

type PrismaSuite struct{ suite.Suite }

func TestPrismaSuite(t *testing.T) { suite.Run(t, new(PrismaSuite)) }

func (s *PrismaSuite) TestSpeechBoundariesHaveNoWordsUntilTheSegmentIsTranscribed() {
	p, err := New(Options{APIKey: "test-key"})
	s.Require().NoError(err)
	p.handle(message{Type: "speech_start"})
	p.handle(message{Type: "processing"})
	var msg message
	s.Require().NoError(json.Unmarshal(transcriptJSON, &msg))
	p.handle(msg)

	s.Equal(stt.Transcript{Provider: ProviderName, Model: DefaultModel, Mode: stt.ModeFinal,
		Text: "Where is the map?", Language: "en-IN", Utterance: 2,
		AudioDurationMs: 2340, ProcessingTimeMs: 320}, <-p.Events())
	s.Empty(p.Events())
}

func (s *PrismaSuite) TestAnUtteranceErrorLeavesTheStreamOpenForAnotherTranscript() {
	p, err := New(Options{APIKey: "test-key"})
	s.Require().NoError(err)
	p.handle(message{Type: "error", Message: "utterance failed"})
	failure := (<-p.Events()).(stt.Error)
	s.False(failure.Fatal)
	s.ErrorContains(failure.Err, "utterance failed")

	p.handle(message{Type: "transcript", Text: "hello"})
	s.Equal("hello", (<-p.Events()).(stt.Transcript).Text)
}

func (s *PrismaSuite) TestPrisma25CannotDetectTheLanguage() {
	_, err := New(Options{Model: previousModel, APIKey: "test-key", DetectLanguage: true})
	s.ErrorContains(err, "requires one language")
}

func (s *PrismaSuite) TestPrisma25CannotChooseBetweenLanguages() {
	_, err := New(Options{Model: previousModel, APIKey: "test-key", LanguageHints: []string{"hi", "en"}})
	s.ErrorContains(err, "at most 1 language")
}

func (s *PrismaSuite) TestPrisma30RefusesAFifthLanguage() {
	_, err := New(Options{APIKey: "test-key", LanguageHints: []string{"hi", "en", "ta", "te", "kn"}})
	s.ErrorContains(err, "at most 4 language")
}
