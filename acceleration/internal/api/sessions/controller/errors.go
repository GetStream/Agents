package controller

import (
	"context"
	"errors"
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

// LogNotConfigured logs why a session was refused for a setting of this deployment, under the
// request id the caller is told to send: the session's error, which names the setting, and
// Stream's own answer for a Stream app that is missing or refuses its keys. The caller is
// answered in fixed words (refusal.RefusedRequest).
func LogNotConfigured(ctx context.Context, logger *slog.Logger, appID string, err error) {
	if found, ok := errors.AsType[*session.UnkeptError](err); ok {
		logger.WarnContext(ctx, "a session that is not incognito has no Stream app to be kept in",
			"app_id", appID, "request_id", reqctx.RequestIDFrom(ctx), "error", err, "cause", found.Cause)
		return
	}
	if errors.Is(err, session.ErrNotConfigured) {
		logger.WarnContext(ctx, "a session lacks a setting of this deployment",
			"app_id", appID, "request_id", reqctx.RequestIDFrom(ctx), "error", err)
	}
}
