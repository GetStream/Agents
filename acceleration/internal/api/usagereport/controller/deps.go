// Package controller holds the usage report operations.
package controller

import (
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
)

// Deps is what the usage report controllers ask for. usagereport.Deps implements it.
//
// Policies is nil on a deployment that has none, and its usage reads then say they have no usage
// service: the controller answers not_configured.
type Deps interface {
	Policies() *policy.Enforcer
	Logger() *slog.Logger
}
