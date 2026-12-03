package controller

import (
	"context"
	"errors"
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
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

// logCallerMistake logs why a session create was refused because the request was wrong. The access
// line holds only the error code, so without this line nobody can tell which part of the request
// was refused. It logs only when the caller was told invalid_request. The log holds the error the
// caller read, except when a device is refused over the app's connector bindings, or a call's Stream app has
// no video: that caller gets fixed words instead. The text is redacted and cut (store.SafeLogText), because a client-side
// caller sets its size. It logs at info level because the router did its job, and it never logs the
// request body.
func logCallerMistake(ctx context.Context, logger *slog.Logger, err, answer error) {
	refused, _ := apierr.Of(answer)
	if !session.CallerMistake(err) || refused.Code != "invalid_request" {
		return
	}
	logger.InfoContext(ctx, "a session create was refused for a mistake in the request",
		"request_id", reqctx.RequestIDFrom(ctx), "code", refused.Code, "error", store.SafeLogText(err.Error()))
}
