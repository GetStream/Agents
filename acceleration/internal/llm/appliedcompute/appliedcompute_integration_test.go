//go:build integration

package appliedcompute

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/llmsuite"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/openweights/hosttest"
)

type AppliedComputeIntegrationSuite struct {
	llmsuite.Suite
}

func TestAppliedComputeIntegrationSuite(t *testing.T) {
	suite.Run(t, &AppliedComputeIntegrationSuite{hosttest.Live(t, Host, New, "zai-org/GLM-5.3-Flash")})
}
