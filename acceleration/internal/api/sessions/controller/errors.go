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

// logCallerMistake logs the reason when the router refuses a session create because the request is
// wrong. The access line has only the error code. Without this line, nobody can find the part of the
// request that the router refused.
//
// It logs only when the caller gets invalid_request. Usually the log has the same error text as the
// message to the caller. In two cases, the caller gets a fixed message and the log has the full error:
//   - the connector bindings of the app refuse a device,
//   - Stream Video is not enabled for the Stream app of the call.
//
// store.SafeLogText redacts and cuts the text, because a client-side caller sets its size. It logs
// at info level, because the router did its work correctly. It never logs the request body.
func logCallerMistake(ctx context.Context, logger *slog.Logger, err, answer error) {
	refused, _ := apierr.Of(answer)
	if !session.CallerMistake(err) || refused.Code != "invalid_request" {
		return
	}
	logger.InfoContext(ctx, "a session create was refused for a mistake in the request",
		"request_id", reqctx.RequestIDFrom(ctx), "code", refused.Code, "error", store.SafeLogText(err.Error()))
}
