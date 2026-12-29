package api

import (
	"context"
	"errors"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

const (
	chatRetentionSyncBatchLimit = 500
	chatRetentionPerAppTimeout  = 15 * time.Second
)

// syncChatRetentionForApp synchronizes one app's Stream Chat inactive-channels-by-type rule for
// channel type "agent" with its effective conversation_retention policy. Failures are logged
// rather than returned to API callers because the hourly SyncAllChatRetention task reconciles
// drift once Stream Chat or its scan index is ready.
func (s *Server) syncChatRetentionForApp(ctx context.Context, customerID string) {
	if s.store == nil || s.stream == nil || customerID == "" {
		return
	}
	syncCtx, cancel := context.WithTimeout(ctx, chatRetentionPerAppTimeout)
	defer cancel()
	if _, err := s.syncAppChatRetention(syncCtx, customerID); err != nil {
		s.logger.WarnContext(ctx, "could not sync agent channel retention policy to Stream Chat",
			"app_id", customerID, "error", err)
	}
}

// syncChatRetentionForOrg synchronizes Stream Chat's agent retention rule for every app in the
// organization after an organization policy changes conversation_retention.
func (s *Server) syncChatRetentionForOrg(ctx context.Context, organizationID, callingAppID string) {
	if s.store == nil || s.stream == nil || organizationID == "" {
		return
	}
	appIDs, err := s.store.AppsForOrganization(ctx, organizationID)
	if err != nil {
		s.logger.WarnContext(ctx, "could not list organization apps for Chat retention sync",
			"organization_id", organizationID, "error", err)
		if callingAppID != "" {
			s.syncChatRetentionForApp(ctx, callingAppID)
		}
		return
	}
	seenCalling := false
	for _, appID := range appIDs {
		if appID == callingAppID {
			seenCalling = true
		}
		s.syncChatRetentionForApp(ctx, appID)
	}
	if callingAppID != "" && !seenCalling {
		s.syncChatRetentionForApp(ctx, callingAppID)
	}
}

// syncAppChatRetention resolves customerID's effective conversation_retention and applies it to
// Stream Chat's inactive-channels-by-type rule for channel type "agent" if the app has its own
// Stream app credential and the "agent" channel type exists.
func (s *Server) syncAppChatRetention(ctx context.Context, customerID string) (bool, error) {
	if s.store == nil || s.stream == nil {
		return false, nil
	}
	bound, ok, err := s.streamFor(ctx, customerID)
	if err != nil {
		if errors.Is(err, streamapp.ErrReadOnly) ||
			errors.Is(err, streamapp.ErrStreamAppDisconnected) ||
			errors.Is(err, streamapp.ErrStreamAppMoved) ||
			errors.Is(err, streamapp.ErrDeploymentAppUnknown) {
			return false, nil
		}
		return false, err
	}
	if !ok {
		return false, nil
	}
	// Never let an app falling back to the shared deployment Stream app overwrite the shared
	// deployment app's channel retention rule.
	if s.writesInto(customerID, bound.Identity) != WritesIntoThisApp {
		return false, nil
	}
	readiness, err := s.stream.Readiness(ctx, bound)
	if err != nil {
		return false, err
	}
	if readiness.ChannelType == streamapp.TypeMissing {
		return false, nil
	}
	window, enabled, err := s.store.EffectiveConversationRetention(ctx, customerID)
	if err != nil {
		return false, err
	}
	return s.stream.SyncAgentRetention(ctx, bound, window, enabled)
}

// SyncAllChatRetention reconciles Stream Chat's inactive-channels-by-type rule for channel type
// "agent" across every known Agents app (both newly provisioned apps and pre-GA backfill).
func (s *Server) SyncAllChatRetention(ctx context.Context) error {
	if s.store == nil || s.stream == nil {
		return nil
	}
	var firstErr error
	var after string
	for {
		appIDs, err := s.store.ListAppIDs(ctx, after, chatRetentionSyncBatchLimit)
		if err != nil {
			return err
		}
		if len(appIDs) == 0 {
			break
		}
		for _, appID := range appIDs {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			syncCtx, cancel := context.WithTimeout(ctx, chatRetentionPerAppTimeout)
			_, err := s.syncAppChatRetention(syncCtx, appID)
			cancel()
			if err != nil {
				s.logger.WarnContext(ctx, "could not reconcile agent channel retention policy in Stream Chat",
					"app_id", appID, "error", err)
				if firstErr == nil {
					firstErr = err
				}
			}
		}
		after = appIDs[len(appIDs)-1]
		if len(appIDs) < chatRetentionSyncBatchLimit {
			break
		}
	}
	return firstErr
}
