package gnani

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

type TimbreSuite struct{ suite.Suite }

func TestTimbreSuite(t *testing.T) { suite.Run(t, new(TimbreSuite)) }

func (s *TimbreSuite) TestOnlyTimbre25TakesHinglishAndAnIntermediateSpeed() {
	speed := 1.1
	p, err := New(Options{APIKey: "test-key", Model: timbre25, Language: "hi-en", Speed: &speed})
	s.Require().NoError(err)
	s.Equal("Nalini", p.Voice())

	_, err = New(Options{APIKey: "test-key", Language: "hi-en"})
	s.Require().ErrorIs(err, ErrRefused)
	_, err = New(Options{APIKey: "test-key", Speed: &speed})
	s.Require().ErrorIs(err, ErrRefused)
}

func (s *TimbreSuite) TestTheTextLimitCountsUnicodeCharactersAcrossDeltas() {
	p, err := New(Options{APIKey: "test-key"})
	s.Require().NoError(err)
	s.Require().NoError(p.Start(s.T().Context()))
	req := tts.Request{ID: "hi", Text: strings.Repeat("क", 2047)}
	s.Require().NoError(p.Synthesize(req))
	s.ErrorContains(p.Synthesize(tts.Request{ID: "hi", Text: "कक"}), "2048 characters")
	s.NoError(p.Synthesize(tts.Request{ID: "hi", Text: "क"}), "a refused delta must leave the original text unchanged")
	s.NoError(p.Close())
}

func (s *TimbreSuite) TestAKeyIsRequiredToOfferTheVoice() {
	s.T().Setenv("GNANI_API_KEY", "")
	_, err := New(Options{})
	s.ErrorContains(err, "GNANI_API_KEY")
}

func (s *TimbreSuite) TestInterruptLetsANewSentenceReplaceUnfinishedText() {
	p, err := New(Options{APIKey: "test-key"})
	s.Require().NoError(err)
	s.Require().NoError(p.Start(s.T().Context()))
	for i := range maxUtterances {
		s.Require().NoError(p.Synthesize(tts.Request{ID: strconv.Itoa(i), Text: "unfinished"}))
	}
	newText := tts.Request{ID: "next", Text: "new sentence"}
	s.ErrorContains(p.Synthesize(newText), "too many unfinished utterances")
	s.Require().NoError(p.Interrupt())
	s.NoError(p.Synthesize(newText))
	s.NoError(p.Close())
}
