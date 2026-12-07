package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// pendingExtractionFor is how long an add mem0 queued is kept waiting on. mem0 has been seen to
// start extracting an exchange ten minutes after queueing it (lateExtraction in internal/agent).
const pendingExtractionFor = 15 * time.Minute

// MemoryExtractions are the adds of each session that mem0 queued and has not said it extracted
// (mem0.Pending), in the Redis every router shares: the router that ran a session made its adds,
// and the deletion of the session, which waits for them, may reach another. Without Redis none
// are kept, and a session is forgotten without waiting.
type MemoryExtractions struct {
	store *Store
}

// Queued keeps the event of a session's add for pendingExtractionFor from now, in one round trip.
func (r *MemoryExtractions) Queued(ctx context.Context, appID, runID, eventID string) error {
	if appID == "" || runID == "" || eventID == "" {
		return stack.Wrap(errors.New("store: a queued add needs an app, a session and an event"))
	}
	client := r.store.sharedRedis()
	if client == nil {
		return nil
	}
	key := r.store.redisKey(memoryExtractionsKey(appID, runID))
	for _, response := range client.DoMulti(ctx,
		client.B().Sadd().Key(key).Member(eventID).Build(),
		client.B().Pexpire().Key(key).Milliseconds(pendingExtractionFor.Milliseconds()).Build(),
	) {
		if err := response.Error(); err != nil {
			return stack.Wrap(fmt.Errorf("store: note a queued memory add: %w", err))
		}
	}
	return nil
}

// Of are the events of a session's adds still kept.
func (r *MemoryExtractions) Of(ctx context.Context, appID, runID string) ([]string, error) {
	client := r.store.sharedRedis()
	if client == nil {
		return nil, nil
	}
	events, err := client.Do(ctx, client.B().Smembers().Key(r.store.redisKey(memoryExtractionsKey(appID, runID))).Build()).AsStrSlice()
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("store: queued memory adds: %w", err))
	}
	return events, nil
}

// Settled drops the events of a session's adds that mem0 finished.
func (r *MemoryExtractions) Settled(ctx context.Context, appID, runID string, eventIDs []string) error {
	client := r.store.sharedRedis()
	if client == nil || len(eventIDs) == 0 {
		return nil
	}
	err := client.Do(ctx, client.B().Srem().Key(r.store.redisKey(memoryExtractionsKey(appID, runID))).Member(eventIDs...).Build()).Error()
	if err != nil {
		return stack.Wrap(fmt.Errorf("store: settle queued memory adds: %w", err))
	}
	return nil
}

func memoryExtractionsKey(appID, runID string) string {
	return "memory_extractions:{" + appID + "}:" + runID
}
