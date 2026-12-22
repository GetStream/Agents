//go:build integration

package bytedance

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/ttssuite"
)

// BytedanceIntegrationSuite inherits what every provider owes a live call from ttssuite.
// TODO(verify): run with BYTEDANCE_API_KEY against the real service; the live suite has not
// been run for this change, and no vendor time-to-first-audio figure is published.
type BytedanceIntegrationSuite struct {
	ttssuite.Suite
}

func TestBytedanceIntegrationSuite(t *testing.T) {
	suite.Run(t, &BytedanceIntegrationSuite{Suite: ttssuite.Suite{
		New: func() ttssuite.Provider {
			provider, err := New(Options{})
			require.NoError(t, err)
			return provider
		},
		Requires:           []string{"BYTEDANCE_API_KEY"},
		Interruptible:      true,
		MaxTimeToFirstByte: 2_000,
		Timeout:            time.Minute,
	}})
}
