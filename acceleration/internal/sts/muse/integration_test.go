//go:build integration

package muse

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts/stssuite"
)

type MuseIntegrationSuite struct {
	stssuite.Suite
}

func TestMuseIntegrationSuite(t *testing.T) {
	suite.Run(t, &MuseIntegrationSuite{Suite: stssuite.Suite{
		New: func(ask stssuite.Ask) sts.STS {
			// The tools asked for are left out: the model calls none, as its capabilities say.
			provider, err := New(Options{Instructions: ask.Instructions})
			require.NoError(t, err)
			return provider
		},
		Requires: []string{apiKeyEnvVar},
	}})
}

// The shared prompt test runs only for a model that takes typed turns, which Muse does not,
// yet its Prompt works through a developer instruction.
func (s *MuseIntegrationSuite) TestAPromptMakesMuseSpeakUnasked() {
	provider := s.Started(stssuite.Ask{Instructions: "Answer in one short sentence."})
	defer s.Hangup(provider)

	s.Require().NoError(provider.Prompt("Greet the caller warmly in one sentence."))
	reply := s.Spoken(provider)
	s.NotEmpty(reply.Chunks, "the model should have greeted the caller")
	s.False(reply.Complete.Interrupted)
	s.NotEmpty(reply.Said, "the greeting is written down")
}
