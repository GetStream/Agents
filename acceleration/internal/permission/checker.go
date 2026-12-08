package permission

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quota"
)

// Checker runs both checks in ROUTER_PERMISSIONS_MODE, and in shadow counts and logs what enforce
// would have refused.
type Checker struct {
	mode   config.PermissionsMode
	logger *slog.Logger
	// logs limits the shadow log lines to one a minute per app, and per operation for check 1,
	// since every guest of an app would log the same line.
	logs quota.Throttle
}

// NewChecker returns the router's Checker. It logs a warning when mode is shadow or off, since
// end-user devices are then not refused.
func NewChecker(mode config.PermissionsMode, logger *slog.Logger) *Checker {
	switch mode {
	case config.PermissionsOff:
		logger.Warn("permissions are off: end-user devices are refused nothing", "set", "ROUTER_PERMISSIONS_MODE")
	case config.PermissionsShadow:
		logger.Warn("permissions are in shadow: refusals are logged as would refuse and "+
			"the request is admitted", "set", "ROUTER_PERMISSIONS_MODE")
	}
	return &Checker{mode: mode, logger: logger}
}

// Operation decides whether a device of appID with set may call operation.
func (c *Checker) Operation(ctx context.Context, set Set, operation, appID string) OperationResult {
	result := decideOperation(c.mode, set, operation)
	if !result.Shadow {
		return result
	}
	WouldRefuse.WithLabelValues("operation", string(set.Line()), operation).Inc()
	if c.logs.Due(appID+"\x00"+operation, time.Minute) {
		c.logger.InfoContext(ctx, "would refuse a device an operation",
			"kind", set.Line(), "operation", operation, "listed", result.Listed, "missing", result.Missing)
	}
	return result
}

// Session decides what a device of appID with set may have of session sessionID. asked holds the
// features that the device's request turned on, and configured those that the agent config turned
// on. inherited holds the permissions that the session it carries on already used. They are not
// checked again.
func (c *Checker) Session(ctx context.Context, set Set, asked, configured Features, inherited []Name, appID, sessionID string) SessionResult {
	result := decideSession(c.mode, set, asked, configured, inherited)
	if !result.Shadow {
		return result
	}
	for _, name := range slices.Concat(result.Dropped, result.Missing) {
		WouldRefuse.WithLabelValues("session", string(set.Line()), string(name)).Inc()
	}
	if c.logs.Due(appID, time.Minute) {
		c.logger.InfoContext(ctx, "would refuse a device a session feature", "app_id", appID,
			"session", sessionID, "kind", set.Line(), "missing", result.Missing, "dropped", result.Dropped)
	}
	return result
}
