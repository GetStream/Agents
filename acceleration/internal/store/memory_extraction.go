package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/redis/rueidis"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// pendingExtractionFor is how long an add mem0 queued is kept waiting on. mem0 has been seen to
// start extracting an exchange ten minutes after queueing it (lateExtraction in internal/agent).
const pendingExtractionFor = 15 * time.Minute

// MemoryExtractions are the adds that mem0 has not said it extracted (mem0.Pending), in the Redis
// every router shares: the router that ran a session made its adds, and the deletion of the
// session or of its user, which waits for them, may reach another. An add is noted under each
// of what mem0.Pending names, a session and a user, in one sorted set each. Each note is scored
// by when it was written and kept pendingExtractionFor: a long session's notes do not pile up,
// since each write trims the older ones and a read skips them. A note settled under one of what
// it is of is hidden under the others too, by the app's settled set, so the add is not read
// again under them. Without Redis none are kept, and a session or a user is forgotten without
// waiting.
type MemoryExtractions struct {
	store *Store
}

// Adding notes an add about to be sent, under marker, under each of of.
func (r *MemoryExtractions) Adding(ctx context.Context, appID string, of []string, marker string) error {
	return r.write(ctx, appID, of, "", marker)
}

// Queued swaps the note marker for eventID under each of of, or drops it when eventID is empty,
// in one round trip.
func (r *MemoryExtractions) Queued(ctx context.Context, appID string, of []string, marker, eventID string) error {
	return r.write(ctx, appID, of, marker, eventID)
}

// write drops the note dropped and adds the note added under each of of, either of them empty for
// none, trims the notes older than pendingExtractionFor and keeps each key that long, in one round
// trip.
func (r *MemoryExtractions) write(ctx context.Context, appID string, of []string, dropped, added string) error {
	if appID == "" || len(of) == 0 || slices.Contains(of, "") || dropped == "" && added == "" {
		return stack.Wrap(errors.New("store: a memory add's note needs an app, what it is of and a note"))
	}
	client := r.store.sharedRedis()
	if client == nil {
		return nil
	}
	now := time.Now()
	var commands rueidis.Commands
	for _, under := range of {
		key := r.store.redisKey(memoryExtractionsKey(appID, under))
		commands = append(commands,
			client.B().Zremrangebyscore().Key(key).Min("-inf").Max("("+strconv.FormatInt(now.Add(-pendingExtractionFor).UnixMilli(), 10)).Build())
		// The event is added before the marker is dropped: a pipeline is not atomic, and a
		// reader between the two then sees both rather than neither.
		if added != "" {
			commands = append(commands,
				client.B().Zadd().Key(key).ScoreMember().ScoreMember(float64(now.UnixMilli()), added).Build(),
				client.B().Pexpire().Key(key).Milliseconds(pendingExtractionFor.Milliseconds()).Build())
		}
		if dropped != "" {
			commands = append(commands, client.B().Zrem().Key(key).Member(dropped).Build())
		}
	}
	for _, response := range client.DoMulti(ctx, commands...) {
		if err := response.Error(); err != nil {
			return stack.Wrap(fmt.Errorf("store: note a memory add: %w", err))
		}
	}
	return nil
}

// Of are the notes under of written within pendingExtractionFor and not settled, with when each
// was written.
func (r *MemoryExtractions) Of(ctx context.Context, appID, of string) (map[string]time.Time, error) {
	client := r.store.sharedRedis()
	if client == nil {
		return nil, nil
	}
	scored, err := client.Do(ctx, client.B().Zdiff().Numkeys(2).
		Key(r.store.redisKey(memoryExtractionsKey(appID, of)), r.store.redisKey(memoryExtractionsKey(appID, settledNotes))).
		Withscores().Build()).AsZScores()
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("store: memory adds' notes: %w", err))
	}
	since := time.Now().Add(-pendingExtractionFor).UnixMilli()
	notes := make(map[string]time.Time, len(scored))
	for _, note := range scored {
		if int64(note.Score) >= since {
			notes[note.Member] = time.UnixMilli(int64(note.Score))
		}
	}
	return notes, nil
}

// Settled drops notes under of and adds them to the app's settled set, which hides them under
// what else their adds are of, in one round trip. The settled set keeps each pendingExtractionFor
// from when it settled, longer than any note of it is kept.
func (r *MemoryExtractions) Settled(ctx context.Context, appID, of string, notes []string) error {
	client := r.store.sharedRedis()
	if client == nil || len(notes) == 0 {
		return nil
	}
	now := time.Now()
	settled := r.store.redisKey(memoryExtractionsKey(appID, settledNotes))
	adding := client.B().Zadd().Key(settled).ScoreMember()
	for _, note := range notes {
		adding = adding.ScoreMember(float64(now.UnixMilli()), note)
	}
	for _, response := range client.DoMulti(ctx,
		client.B().Zrem().Key(r.store.redisKey(memoryExtractionsKey(appID, of))).Member(notes...).Build(),
		client.B().Zremrangebyscore().Key(settled).Min("-inf").Max("("+strconv.FormatInt(now.Add(-pendingExtractionFor).UnixMilli(), 10)).Build(),
		adding.Build(),
		client.B().Pexpire().Key(settled).Milliseconds(pendingExtractionFor.Milliseconds()).Build(),
	) {
		if err := response.Error(); err != nil {
			return stack.Wrap(fmt.Errorf("store: drop memory adds' notes: %w", err))
		}
	}
	return nil
}

// settledNotes names the app's settled set among the keys of what notes are of, which mem0.Pending
// prefixes with what they name ("run:", "user:").
const settledNotes = "settled"

// memoryExtractionsKey hashes on the app, so the keys one write or read touches share a slot.
func memoryExtractionsKey(appID, of string) string {
	return "memory_extractions:{" + appID + "}:" + of
}
