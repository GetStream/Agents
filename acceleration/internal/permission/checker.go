package permission

import (
	"context"
	"log/slog"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quota"
)

// Checker runs both checks in ROUTER_PERMISSIONS_MODE, and in shadow counts and logs what enforce
// would have refused.
type Checker struct {
	mode config.PermissionsMode
	// enforced are the apps checked in enforce when mode is shadow.
	enforced map[string]bool
	logger   *slog.Logger
	// logs limits the shadow log lines to one a minute per app and operation for check 1, and per
	// app and outcome for check 2, since every guest of an app would log the same line. Refusals
	// and drops are throttled apart, so frequent drops cannot hide a rare refusal.
	logs quota.Throttle
}

// NewChecker returns the router's Checker. It logs a warning when the mode is shadow or off, since
// end-user devices are then not refused, with the apps listed in enforce_apps.
func NewChecker(settings config.Permissions, logger *slog.Logger) *Checker {
	enforced := make(map[string]bool, len(settings.EnforceApps))
	for _, app := range settings.EnforceApps {
		enforced[app] = true
	}
	warned := []any{"set", "ROUTER_PERMISSIONS_MODE"}
	if len(enforced) > 0 {
		warned = append(warned, "enforce_apps", settings.EnforceApps)
	}
	switch {
	case settings.Mode == config.PermissionsOff && len(enforced) > 0:
		logger.Warn("permissions are off: end-user devices are refused nothing, in the listed apps too", warned...)
	case settings.Mode == config.PermissionsOff:
		logger.Warn("permissions are off: end-user devices are refused nothing", warned...)
	case settings.Mode == config.PermissionsShadow && len(enforced) > 0:
		logger.Warn("permissions are in shadow, and in enforce for the listed apps: in the other apps refusals "+
			"are logged as would refuse and the request is admitted", warned...)
	case settings.Mode == config.PermissionsShadow:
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
	WouldRefuse.WithLabelValues(CheckOperation, string(set.CallerKind()), operation).Inc()
	if c.logs.Due(appID+"\x00"+operation, time.Minute) {
		// app_id is named here, since the context of a relayed socket frame does not carry it.
		c.logger.InfoContext(ctx, "would refuse a device an operation", "app_id", appID,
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
	for _, outcome := range []struct {
		check, message, key string
		names               []Name
	}{
		{CheckSessionRefuse, "would refuse a device a session feature", "missing", result.Missing},
		{CheckSessionDrop, "would take a feature out of a device's session", "dropped", result.Dropped},
	} {
		for _, name := range outcome.names {
			WouldRefuse.WithLabelValues(outcome.check, string(set.CallerKind()), string(name)).Inc()
		}
		if len(outcome.names) > 0 && c.logs.Due(appID+"\x00"+outcome.check, time.Minute) {
			c.logger.InfoContext(ctx, outcome.message, "app_id", appID, "session", sessionID,
				"kind", set.CallerKind(), outcome.key, outcome.names)
		}
	}
	return result
}

// modeOf is the mode the checks of appID run in.
func (c *Checker) modeOf(appID string) config.PermissionsMode {
	// off wins over the list, so that one setting stops every refusal in an incident.
	if c.mode != config.PermissionsOff && c.enforced[appID] {
		return config.PermissionsEnforce
	}
	return c.mode
}
