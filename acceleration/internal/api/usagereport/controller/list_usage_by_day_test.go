package controller

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/usagereport/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
)

type ListUsageByDaySuite struct {
	suite.Suite
}

func TestListUsageByDaySuite(t *testing.T) {
	suite.Run(t, new(ListUsageByDaySuite))
}

// noPolicies carries a deployment with no policy enforcer, and so no usage service.
type noPolicies struct {
	deps.Container
}

func (noPolicies) Policies() *policy.Enforcer { return nil }

// Defect: a server with no policies at all answering the usage list with a nil pointer panic
// rather than not_configured.
func (s *ListUsageByDaySuite) TestADeploymentWithNoPoliciesIsNotConfigured() {
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	c := ListUsageByDay{Deps: noPolicies{}}

	_, err := c.Handle(s.T().Context(), &payload.ListUsageByDayInput{From: day, To: day})

	refused, ok := apierr.Of(err)
	s.Require().True(ok, "%v", err)
	s.Equal(apierr.NotConfigured("usage", "this deployment cannot read usage"), refused)
}
