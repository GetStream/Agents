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
	mode config.PermissionsMode
	// enforced are the apps checked in enforce whatever mode says.
	enforced map[string]bool
	logger   *slog.Logger
	// logs limits the shadow log lines to one a minute per app, and per operation for check 1,
	// since every guest of an app would log the same line.
	logs quota.Throttle
}

// NewChecker returns the router's Checker. It logs a warning when the mode is shadow or off, since
// end-user devices are then not refused, with how many apps are in enforce all the same.
func NewChecker(settings config.Permissions, logger *slog.Logger) *Checker {
	enforced := make(map[string]bool, len(settings.EnforceApps))
	for _, app := range settings.EnforceApps {
		enforced[app] = true
	}
	warned := []any{"set", "ROUTER_PERMISSIONS_MODE"}
	if len(enforced) > 0 {
		warned = append(warned, "apps_in_enforce", len(enforced))
	}
	switch settings.Mode {
	case config.PermissionsOff:
		logger.Warn("permissions are off: end-user devices are refused nothing", warned...)
	case config.PermissionsShadow:
		logger.Warn("permissions are in shadow: refusals are logged as would refuse and "+
			"the request is admitted", warned...)
	}
	return &Checker{mode: settings.Mode, enforced: enforced, logger: logger}
}

// Operation decides whether a device of appID with set may call operation.
func (c *Checker) Operation(ctx context.Context, set Set, operation, appID string) OperationResult {
	result := decideOperation(c.modeOf(appID), set, operation)
	if !result.Shadow {
		return result
	}
	WouldRefuse.WithLabelValues("operation", string(set.CallerKind()), operation).Inc()
	if c.logs.Due(appID+"\x00"+operation, time.Minute) {
		c.logger.InfoContext(ctx, "would refuse a device an operation",
			"kind", set.CallerKind(), "operation", operation, "listed", result.Listed, "missing", result.Missing)
	}
	return result
}

// Session decides what a device of appID with set may have of session sessionID, as decideSession
// does. inherited holds the permissions that the session it carries on already used.
func (c *Checker) Session(ctx context.Context, set Set, asked, configured Features, inherited []Name, appID, sessionID string) SessionResult {
	result := decideSession(c.modeOf(appID), set, asked, configured, inherited)
	if !result.Shadow {
		return result
	}
	for _, name := range slices.Concat(result.Dropped, result.Missing) {
		WouldRefuse.WithLabelValues("session", string(set.CallerKind()), string(name)).Inc()
	}
	if c.logs.Due(appID, time.Minute) {
		c.logger.InfoContext(ctx, "would refuse a device a session feature",
			"session", sessionID, "kind", set.CallerKind(), "missing", result.Missing, "dropped", result.Dropped)
	}
	return result
}

// modeOf is the mode the checks of appID run in.
func (c *Checker) modeOf(appID string) config.PermissionsMode {
	if c.enforced[appID] {
		return config.PermissionsEnforce
	}
	return c.mode
}
