//go:build integration

package policy

import (
	"sync"
	"sync/atomic"
	"time"
)

// unfundedPair is two routers sharing holds through one Redis, for an organization whose only
// credit is balance of trial credit, which each has read.
func (s *PolicySuite) unfundedPair(balance int64, change ...func(*Settings)) (a, b *reading) {
	s.usage().Trial(s.T(), s.org, balance)
	_, redisA := s.redis()
	_, redisB := s.redis()
	return s.sharer(redisA, change...), s.sharer(redisB, change...)
}

// race has each router try to reserve units of unit at once, all starting together, and says
// how many were admitted.
func (s *PolicySuite) race(routers []*reading, units int, unit int64) int64 {
	var admitted atomic.Int64
	start := make(chan struct{})
	var tries sync.WaitGroup
	for _, router := range routers {
		for range units {
			tries.Go(func() {
				<-start
				if router.Reserve(s.owner(), newID(), unit, time.Minute) == nil {
					admitted.Add(1)
				}
			})
		}
	}
	close(start)
	tries.Wait()
	return admitted.Load()
}

func (s *PolicySuite) TestTwoRoutersRacingNeverReserveMoreThanTheBalance() {
	const unit, units = 100_000, 10
	a, b := s.unfundedPair(units * unit)

	s.EqualValues(units, s.race([]*reading{a, b}, units, unit), "the balance covers ten units, wherever they are asked")
}
