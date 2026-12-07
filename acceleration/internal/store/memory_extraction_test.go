//go:build integration

package store

import "time"

func (s *StoreSuite) TestASessionsQueuedMemoryAddsAreKeptUntilSettled() {
	s.Require().NoError(s.store.MemoryExtractions.Queued(s.ctx, "acme", "session-1", "event-1"))
	s.Require().NoError(s.store.MemoryExtractions.Queued(s.ctx, "acme", "session-1", "event-2"))
	s.Require().NoError(s.store.MemoryExtractions.Queued(s.ctx, "acme", "session-2", "event-3"))
	s.Require().NoError(s.store.MemoryExtractions.Queued(s.ctx, "globex", "session-1", "event-4"))

	events, err := s.store.MemoryExtractions.Of(s.ctx, "acme", "session-1")
	s.Require().NoError(err)
	s.ElementsMatch([]string{"event-1", "event-2"}, events, "neither another session's nor another app's")

	s.Require().NoError(s.store.MemoryExtractions.Settled(s.ctx, "acme", "session-1", []string{"event-1"}))
	events, err = s.store.MemoryExtractions.Of(s.ctx, "acme", "session-1")
	s.Require().NoError(err)
	s.Equal([]string{"event-2"}, events)
}

func (s *StoreSuite) TestAQueuedMemoryAddIsKeptOneRoundTripAndExpires() {
	s.Equal(1, s.countRedis(func() {
		s.Require().NoError(s.store.MemoryExtractions.Queued(s.ctx, "acme", "session-1", "event-1"))
	}), "adding and expiring are one pipeline")

	redis := s.store.sharedRedis()
	ttl, err := redis.Do(s.ctx, redis.B().Pttl().Key(s.store.redisKey(memoryExtractionsKey("acme", "session-1"))).Build()).AsInt64()
	s.Require().NoError(err)
	s.InDelta(pendingExtractionFor.Milliseconds(), ttl, float64(time.Minute.Milliseconds()))
}

func (s *StoreSuite) TestASessionWithNoQueuedMemoryAddsHasNone() {
	events, err := s.store.MemoryExtractions.Of(s.ctx, "acme", "never-remembered")

	s.Require().NoError(err)
	s.Empty(events)
}
