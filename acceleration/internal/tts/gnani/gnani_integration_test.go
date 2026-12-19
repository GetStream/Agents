//go:build integration

package gnani

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/ttssuite"
)

type timbreIntegrationSuite struct {
	ttssuite.Suite
	model string
}

func TestTimbreIntegrationSuite(t *testing.T) {
	for _, model := range []string{timbre25, timbre30} {
		t.Run(model, func(t *testing.T) {
			suite.Run(t, &timbreIntegrationSuite{model: model, Suite: ttssuite.Suite{
				New: func() ttssuite.Provider {
					p, err := New(Options{Model: model, Language: "en-IN"})
					require.NoError(t, err)
					return p
				},
				Requires: []string{"GNANI_API_KEY"}, Interruptible: true,
			}})
		})
	}
}

func (s *timbreIntegrationSuite) TestAnotherVoiceSpeaksHindiAtAnAcceptedSpeed() {
	voice, speed := "Avinash", 1.2
	if s.model == timbre25 {
		voice, speed = "Bhavna", 1.1
	}
	p, err := New(Options{Model: s.model, Voice: voice, Speed: &speed})
	s.Require().NoError(err)
	s.Start(p)
	defer s.Hangup(p)

	done, chunks := s.Say(p, tts.Request{Text: "नमस्ते, आपका दिन शुभ हो।", Language: "hi", Final: true})
	s.False(done.Interrupted)
	s.Positive(done.AudioDurationMs)
	for _, chunk := range chunks {
		if audio.Audible(chunk.Audio.Samples) {
			return
		}
	}
	s.Fail("synthesis contained no audible speech")
}
