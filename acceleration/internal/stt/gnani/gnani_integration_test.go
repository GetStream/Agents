//go:build integration

package gnani

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt/sttsuite"
)

type PrismaIntegrationSuite struct{ sttsuite.Suite }

func TestPrismaIntegrationSuite(t *testing.T) {
	for _, model := range []string{previousModel, DefaultModel} {
		t.Run(model, func(t *testing.T) {
			suite.Run(t, &PrismaIntegrationSuite{sttsuite.Suite{
				New: func() stt.STT {
					provider, err := New(Options{Model: model, DetectLanguage: model == DefaultModel})
					require.NoError(t, err)
					return provider
				},
				Requires: []string{"GNANI_API_KEY"}, FinalOnly: true, SettlesOnClose: true, ClockFixture: "saturday_seven_thirty.wav",
			}})
		})
	}
}
