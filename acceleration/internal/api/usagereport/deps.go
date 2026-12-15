package usagereport

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/usagereport/controller"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
)

// Deps holds what the usage report feature runs on: the core process container plus the policy
// enforcer, which reads the usage service.
type Deps struct {
	deps.Container
	policies *policy.Enforcer
}

// NewDeps builds the usage report feature's Deps. policies may be nil.
func NewDeps(container deps.Container, policies *policy.Enforcer) Deps {
	return Deps{Container: container, policies: policies}
}

// Policies is the policy enforcer, or nil on a deployment that has none.
func (d Deps) Policies() *policy.Enforcer {
	return d.policies
}

var _ controller.Deps = Deps{}
