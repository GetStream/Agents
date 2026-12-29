//go:build integration

package bytedance

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt/sttsuite"
)

// BytedanceIntegrationSuite inherits what every provider owes a call from sttsuite.
// Ending the audio stream sends the last marker, which asks the server to settle the tail.
type BytedanceIntegrationSuite struct {
	sttsuite.Suite
}

func TestBytedanceIntegrationSuite(t *testing.T) {
	suite.Run(t, &BytedanceIntegrationSuite{Suite: sttsuite.Suite{
		New: func() stt.STT {
			provider, err := New(Options{})
			require.NoError(t, err)
			return provider
		},
		Requires:       []string{apiKeyEnvVar, appKeyEnvVar},
		SettlesOnClose: true,
	}})
}
