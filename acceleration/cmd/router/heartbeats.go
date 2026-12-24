package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

// startHeartbeats says, every session.HeartbeatEvery until ctx is done, that this router still
// runs each of its sessions, so a stop on another router does not take one whose claim in the
// directory lapsed for a while for a session nobody runs (Manager.CloseRow).
func startHeartbeats(ctx context.Context, sessions *session.Manager, logger *slog.Logger) {
	goroutine.Go(ctx, func() {
		ticker := time.NewTicker(session.HeartbeatEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := sessions.Beat(ctx); err != nil && ctx.Err() == nil {
					logger.Warn("could not say which sessions this router runs", "error", err)
				}
			}
		}
	})
}
