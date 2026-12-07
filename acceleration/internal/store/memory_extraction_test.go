//go:build integration

package store

import (
	"maps"
	"slices"
	"strconv"
	"time"
)

func (s *StoreSuite) TestAnAddsNoteIsSwappedForItsEventAndDroppedWhenSettled() {
	s.Require().NoError(s.store.MemoryExtractions.Adding(s.ctx, "acme", []string{"session-1"}, "adding:a"))
	s.Require().NoError(s.store.MemoryExtractions.Adding(s.ctx, "acme", []string{"session-1"}, "adding:b"))
	s.Require().NoError(s.store.MemoryExtractions.Adding(s.ctx, "acme", []string{"session-2"}, "adding:c"))
	s.Require().NoError(s.store.MemoryExtractions.Adding(s.ctx, "globex", []string{"session-1"}, "adding:d"))

	s.Require().NoError(s.store.MemoryExtractions.Queued(s.ctx, "acme", []string{"session-1"}, "adding:a", "event-1"))
	s.Require().NoError(s.store.MemoryExtractions.Queued(s.ctx, "acme", []string{"session-1"}, "adding:b", ""))

	notes, err := s.store.MemoryExtractions.Of(s.ctx, "acme", "session-1")
	s.Require().NoError(err)
	s.Equal([]string{"event-1"}, slices.Collect(maps.Keys(notes)), "neither another session's nor another app's, and an add that ended names nothing")
	s.WithinDuration(time.Now(), notes["event-1"], 5*time.Second)

	s.Require().NoError(s.store.MemoryExtractions.Settled(s.ctx, "acme", "session-1", []string{"event-1"}))
	notes, err = s.store.MemoryExtractions.Of(s.ctx, "acme", "session-1")
	s.Require().NoError(err)
	s.Empty(notes)
}

// Pre-merge review, concern 1: a long session's notes do not pile up. One older than
// pendingExtractionFor is not read, and the next write trims it.
func (s *StoreSuite) TestANoteOlderThanAnExtractionTakesIsNeitherReadNorKept() {
	redis := s.store.sharedRedis()
	key := s.store.redisKey(memoryExtractionsKey("acme", "session-1"))
	old := time.Now().Add(-pendingExtractionFor - time.Minute).UnixMilli()
	s.Require().NoError(redis.Do(s.ctx, redis.B().Zadd().Key(key).ScoreMember().
		ScoreMember(float64(old), "event-old").Build()).Error())

	notes, err := s.store.MemoryExtractions.Of(s.ctx, "acme", "session-1")
	s.Require().NoError(err)
	s.Empty(notes, "a note older than pendingExtractionFor is not read")

	s.Require().NoError(s.store.MemoryExtractions.Adding(s.ctx, "acme", []string{"session-1"}, "adding:new"))
	kept, err := redis.Do(s.ctx, redis.B().Zrange().Key(key).Min("-inf").Max("+inf").Byscore().Build()).AsStrSlice()
	s.Require().NoError(err)
	s.Equal([]string{"adding:new"}, kept, "a write trims the old notes "+strconv.FormatInt(old, 10))
}

// AI-4859: an add is noted under its session and its user, so truncating the user waits for it
// too, in the same round trip, and each note expires.
func (s *StoreSuite) TestAnAddsNoteIsWrittenUnderEachOfWhatItIsOfInOneRoundTripAndExpires() {
	of := []string{"run:session-1", "user:alice"}
	s.Require().NoError(s.store.MemoryExtractions.Adding(s.ctx, "acme", of, "adding:a"))
	s.Equal(1, s.countRedis(func() {
		s.Require().NoError(s.store.MemoryExtractions.Queued(s.ctx, "acme", of, "adding:a", "event-1"))
	}), "trimming, swapping and expiring are one pipeline")

	redis := s.store.sharedRedis()
	for _, under := range of {
		notes, err := s.store.MemoryExtractions.Of(s.ctx, "acme", under)
		s.Require().NoError(err)
		s.Equal([]string{"event-1"}, slices.Collect(maps.Keys(notes)), under)
		ttl, err := redis.Do(s.ctx, redis.B().Pttl().Key(s.store.redisKey(memoryExtractionsKey("acme", under))).Build()).AsInt64()
		s.Require().NoError(err)
		s.InDelta(pendingExtractionFor.Milliseconds(), ttl, float64(time.Minute.Milliseconds()), under)
	}
}

func (s *StoreSuite) TestASessionWithNoNotedAddsHasNone() {
	notes, err := s.store.MemoryExtractions.Of(s.ctx, "acme", "never-remembered")

	s.Require().NoError(err)
	s.Empty(notes)
}
