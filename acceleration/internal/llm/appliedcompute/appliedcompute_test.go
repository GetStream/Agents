package appliedcompute

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/openweights/hosttest"
)

type AppliedComputeSuite struct {
	hosttest.Unit
}

func TestAppliedComputeSuite(t *testing.T) {
	suite.Run(t, &AppliedComputeSuite{hosttest.Unit{
		Host:          Host,
		New:           New,
		Model:         "zai-org/GLM-5.3-Flash",
		ThinkingModel: "zai-org/GLM-5.3-Flash",
	}})
}
