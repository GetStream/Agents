package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/rueidis"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// pendingExtractionFor is how long an add mem0 queued is kept waiting on. mem0 has been seen to
// start extracting an exchange ten minutes after queueing it (lateExtraction in internal/agent).
const pendingExtractionFor = 15 * time.Minute

// MemoryExtractions are the adds of each session that mem0 has not said it extracted
// (mem0.Pending), in the Redis every router shares: the router that ran a session made its adds,
// and the deletion of the session, which waits for them, may reach another. Each note is scored
// by when it was written and kept pendingExtractionFor: a long session's notes do not pile up,
// since each write trims the session's older ones and a read skips them. Without Redis none are
// kept, and a session is forgotten without waiting.
type MemoryExtractions struct {
	store *Store
}

// Adding notes an add of a session about to be sent, under marker.
func (r *MemoryExtractions) Adding(ctx context.Context, appID, runID, marker string) error {
	return r.write(ctx, appID, runID, "", marker)
}

// Queued swaps the note marker for eventID, or drops it when eventID is empty, in one round trip.
func (r *MemoryExtractions) Queued(ctx context.Context, appID, runID, marker, eventID string) error {
	return r.write(ctx, appID, runID, marker, eventID)
}

// write drops the note dropped and adds the note added, either of them empty for none, trims
// the session's notes older than pendingExtractionFor and keeps the key that long, in one round
// trip.
func (r *MemoryExtractions) write(ctx context.Context, appID, runID, dropped, added string) error {
	if appID == "" || runID == "" || dropped == "" && added == "" {
		return stack.Wrap(errors.New("store: a memory add's note needs an app, a session and a note"))
	}
	client := r.store.sharedRedis()
	if client == nil {
		return nil
	}
	key := r.store.redisKey(memoryExtractionsKey(appID, runID))
	now := time.Now()
	commands := rueidis.Commands{
		client.B().Zremrangebyscore().Key(key).Min("-inf").Max("(" + strconv.FormatInt(now.Add(-pendingExtractionFor).UnixMilli(), 10)).Build(),
	}
	if dropped != "" {
		commands = append(commands, client.B().Zrem().Key(key).Member(dropped).Build())
	}
	if added != "" {
		commands = append(commands,
			client.B().Zadd().Key(key).ScoreMember().ScoreMember(float64(now.UnixMilli()), added).Build(),
			client.B().Pexpire().Key(key).Milliseconds(pendingExtractionFor.Milliseconds()).Build())
	}
	for _, response := range client.DoMulti(ctx, commands...) {
		if err := response.Error(); err != nil {
			return stack.Wrap(fmt.Errorf("store: note a memory add: %w", err))
		}
	}
	return nil
}

// Of are a session's notes written within pendingExtractionFor, with when each was written.
func (r *MemoryExtractions) Of(ctx context.Context, appID, runID string) (map[string]time.Time, error) {
	client := r.store.sharedRedis()
	if client == nil {
		return nil, nil
	}
	since := strconv.FormatInt(time.Now().Add(-pendingExtractionFor).UnixMilli(), 10)
	scored, err := client.Do(ctx, client.B().Zrange().Key(r.store.redisKey(memoryExtractionsKey(appID, runID))).
		Min(since).Max("+inf").Byscore().Withscores().Build()).AsZScores()
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("store: memory adds of a session: %w", err))
	}
	notes := make(map[string]time.Time, len(scored))
	for _, note := range scored {
		notes[note.Member] = time.UnixMilli(int64(note.Score))
	}
	return notes, nil
}

// Settled drops notes of a session.
func (r *MemoryExtractions) Settled(ctx context.Context, appID, runID string, notes []string) error {
	client := r.store.sharedRedis()
	if client == nil || len(notes) == 0 {
		return nil
	}
	err := client.Do(ctx, client.B().Zrem().Key(r.store.redisKey(memoryExtractionsKey(appID, runID))).Member(notes...).Build()).Error()
	if err != nil {
		return stack.Wrap(fmt.Errorf("store: drop memory adds' notes: %w", err))
	}
	return nil
}

func memoryExtractionsKey(appID, runID string) string {
	return "memory_extractions:{" + appID + "}:" + runID
}
