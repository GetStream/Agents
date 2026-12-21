//go:build integration

package mistral

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/llmsuite"
)

type MistralIntegrationSuite struct {
	llmsuite.Suite
}

func TestMistralIntegrationSuite(t *testing.T) {
	suite.Run(t, &MistralIntegrationSuite{Suite: llmsuite.Suite{
		New: func() llm.LLM {
			provider, err := New(Options{})
			require.NoError(t, err)
			return provider
		},
		Requires: []string{apiKeyEnvVar},
	}})
}

// Mistral5FlashIntegrationSuite holds Mistral 5 Flash to the same behaviour. It always
// thinks, and sends its thinking as content chunks rather than as text of the answer.
type Mistral5FlashIntegrationSuite struct {
	llmsuite.Suite
}

func TestMistral5FlashIntegrationSuite(t *testing.T) {
	suite.Run(t, &Mistral5FlashIntegrationSuite{Suite: llmsuite.Suite{
		New: func() llm.LLM {
			provider, err := New(Options{Model: "mistral-5-flash"})
			require.NoError(t, err)
			return provider
		},
		Requires: []string{apiKeyEnvVar},
	}})
}
