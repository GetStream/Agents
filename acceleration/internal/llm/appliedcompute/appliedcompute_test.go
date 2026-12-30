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
		Model:         "glm-5.3-flash",
		ThinkingModel: "glm-5.3-flash",
	}})
}
