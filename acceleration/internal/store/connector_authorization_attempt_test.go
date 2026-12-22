//go:build integration

package store

import (
	"errors"
	"strconv"
	"sync"
	"time"
)

// attempt stores an open consent attempt for a connection under state.
func (s *StoreSuite) attempt(connection ConnectorConnection, state string) ConnectorAuthorizationAttempt {
	attempt := &ConnectorAuthorizationAttempt{
		ID:            newID(),
		CustomerID:    connection.CustomerID,
		ConnectionID:  connection.ID,
		Kind:          AttemptConsent,
		StateHash:     AuthorizationStateHash(state),
		AttemptSealed: []byte("sealed attempt"),
		KEKVersion:    1,
		ExpiresAt:     time.Now().Add(10 * time.Minute),
	}
	s.Require().NoError(s.store.ConnectorAuthorizationAttempts.Insert(s.ctx, attempt))
	return *attempt
}

// expire moves an attempt's expiry into the past, which no caller can ask for.
func (s *StoreSuite) expire(id string) {
	_, err := s.store.GlobalDB().ExecContext(s.ctx,
		"UPDATE connector_authorization_attempts SET expires_at = now() - interval '1 second' WHERE id = ?", id)
	s.Require().NoError(err)
}

func (s *StoreSuite) TestADeletedConnectionsAttemptCannotBeReadOrConsumed() {
	connection := s.connection("acme-app", nil)
	attempt := s.attempt(connection, "state-of-a-deleted-connection")
	s.Require().NoError(s.store.ConnectorConnections.Delete(s.ctx, "acme-app", connection.ID))

	_, err := s.store.ConnectorAuthorizationAttempts.GetByState(s.ctx, "state-of-a-deleted-connection")
	s.ErrorIs(err, ErrNoAuthorizationAttempt)
	_, err = s.store.ConnectorAuthorizationAttempts.Get(s.ctx, attempt.ID)
	s.ErrorIs(err, ErrNoAuthorizationAttempt)
	_, err = s.store.ConnectorAuthorizationAttempts.Consume(s.ctx, "state-of-a-deleted-connection")
	s.ErrorIs(err, ErrNoAuthorizationAttempt)
}

func (s *StoreSuite) TestADeletedConnectionTakesNoNewAttempt() {
	connection := s.connection("acme-app", nil)
	s.Require().NoError(s.store.ConnectorConnections.Delete(s.ctx, "acme-app", connection.ID))

	err := s.store.ConnectorAuthorizationAttempts.Insert(s.ctx, &ConnectorAuthorizationAttempt{
		ID: newID(), CustomerID: "acme-app", ConnectionID: connection.ID, Kind: AttemptReconnect,
		StateHash: AuthorizationStateHash("too-late"), AttemptSealed: []byte("sealed"), KEKVersion: 1,
		ExpiresAt: time.Now().Add(time.Minute),
	})

	s.ErrorIs(err, ErrNoConnectorConnection)
}

func (s *StoreSuite) TestAnAttemptIsFoundByItsStateAndByItsID() {
	connection := s.connection("acme-app", nil)
	created := s.attempt(connection, "the-state")

	byState, err := s.store.ConnectorAuthorizationAttempts.GetByState(s.ctx, "the-state")
	s.Require().NoError(err)
	s.Equal(created.ID, byState.ID)
	s.Equal(AttemptConsent, byState.Kind)
	s.Equal([]byte("sealed attempt"), byState.AttemptSealed)
	s.Equal(1, byState.KEKVersion)
	s.Equal(connection.ID, byState.ConnectionID)
	s.Nil(byState.ConsumedAt)

	byID, err := s.store.ConnectorAuthorizationAttempts.Get(s.ctx, created.ID)
	s.Require().NoError(err)
	s.Equal(created.ID, byID.ID)
}

func (s *StoreSuite) TestAnAttemptIsNotFoundByAnotherState() {
	s.attempt(s.connection("acme-app", nil), "the-state")

	_, err := s.store.ConnectorAuthorizationAttempts.GetByState(s.ctx, "a-guessed-state")
	s.ErrorIs(err, ErrNoAuthorizationAttempt)
}

func (s *StoreSuite) TestAConsumedAttemptCannotBeConsumedOrReadAgain() {
	created := s.attempt(s.connection("acme-app", nil), "the-state")

	consumed, err := s.store.ConnectorAuthorizationAttempts.Consume(s.ctx, "the-state")
	s.Require().NoError(err)
	s.Equal(created.ID, consumed.ID)
	s.NotNil(consumed.ConsumedAt)

	_, err = s.store.ConnectorAuthorizationAttempts.Consume(s.ctx, "the-state")
	s.ErrorIs(err, ErrNoAuthorizationAttempt, "a replayed callback is refused")
	_, err = s.store.ConnectorAuthorizationAttempts.GetByState(s.ctx, "the-state")
	s.ErrorIs(err, ErrNoAuthorizationAttempt)
	_, err = s.store.ConnectorAuthorizationAttempts.Get(s.ctx, created.ID)
	s.ErrorIs(err, ErrNoAuthorizationAttempt)
}

func (s *StoreSuite) TestAnExpiredAttemptCannotBeReadOrConsumed() {
	created := s.attempt(s.connection("acme-app", nil), "the-state")
	s.expire(created.ID)

	_, err := s.store.ConnectorAuthorizationAttempts.GetByState(s.ctx, "the-state")
	s.ErrorIs(err, ErrNoAuthorizationAttempt)
	_, err = s.store.ConnectorAuthorizationAttempts.Get(s.ctx, created.ID)
	s.ErrorIs(err, ErrNoAuthorizationAttempt)
	_, err = s.store.ConnectorAuthorizationAttempts.Consume(s.ctx, "the-state")
	s.ErrorIs(err, ErrNoAuthorizationAttempt)
}

func (s *StoreSuite) TestCreatingAnAttemptDeletesOnlyTheCustomersExpiredOnes() {
	mine := s.connection("acme-app", nil)
	theirs := s.connection("other-app", nil)
	expired := s.attempt(mine, "expired")
	open := s.attempt(mine, "open")
	theirsExpired := s.attempt(theirs, "theirs")
	s.expire(expired.ID)
	s.expire(theirsExpired.ID)

	fresh := s.attempt(mine, "new")

	var left []string
	s.Require().NoError(s.store.GlobalDB().NewSelect().Table("connector_authorization_attempts").
		Column("id").Scan(s.ctx, &left))
	s.ElementsMatch([]string{open.ID, theirsExpired.ID, fresh.ID}, left,
		"another customer's expired attempt waits for that customer's next one")
}

func (s *StoreSuite) TestAnAttemptForAnotherCustomersConnectionIsRefused() {
	theirs := s.connection("other-app", nil)

	err := s.store.ConnectorAuthorizationAttempts.Insert(s.ctx, &ConnectorAuthorizationAttempt{
		ID: newID(), CustomerID: "acme-app", ConnectionID: theirs.ID, Kind: AttemptConsent,
		StateHash: AuthorizationStateHash("mine"), AttemptSealed: []byte("sealed"), KEKVersion: 1,
		ExpiresAt: time.Now().Add(time.Minute),
	})

	s.ErrorIs(err, ErrNoConnectorConnection)
}

func (s *StoreSuite) TestCallbacksRacingWithOneStateConsumeItExactlyOnce() {
	s.attempt(s.connection("acme-app", nil), "raced-state")

	// Each callback is a router of its own with a pool of its own, connected before they
	// all start at once, so the consumes overlap in Postgres rather than queue on one pool.
	const callbacks = 16
	routers := make([]*Store, callbacks)
	for i := range routers {
		router, err := s.openRouter()
		s.Require().NoError(err)
		s.T().Cleanup(func() { router.Close() })
		s.Require().NoError(router.Ping(s.ctx))
		routers[i] = router
	}
	errs := make([]error, callbacks)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, router := range routers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = router.ConnectorAuthorizationAttempts.Consume(s.ctx, "raced-state")
		}()
	}
	close(start)
	wg.Wait()

	won := 0
	for _, err := range errs {
		if err == nil {
			won++
			continue
		}
		s.True(errors.Is(err, ErrNoAuthorizationAttempt), "a callback that loses is told the state is used: %v", err)
	}
	s.Equal(1, won)
}

func (s *StoreSuite) TestAHandoffReplacesTheBlobItWasReadWithOnce() {
	created := s.attempt(s.connection("acme-app", nil), "the-state")

	s.Require().NoError(s.store.ConnectorAuthorizationAttempts.HandOff(s.ctx, created.ID, created.AttemptSealed, []byte("handed off"), 2, nil))

	handedOff, err := s.store.ConnectorAuthorizationAttempts.Get(s.ctx, created.ID)
	s.Require().NoError(err)
	s.Equal([]byte("handed off"), handedOff.AttemptSealed)
	s.Equal(2, handedOff.KEKVersion)
	s.Nil(handedOff.ConsumedAt, "the callback still consumes it")
	err = s.store.ConnectorAuthorizationAttempts.HandOff(s.ctx, created.ID, created.AttemptSealed, []byte("again"), 2, nil)
	s.ErrorIs(err, ErrNoAuthorizationAttempt, "the blob it was read with is gone")
}

// The data key version is written in the same statement as the blob, so a handoff back to the
// router's key clears it and the row never names a key that did not seal it.
func (s *StoreSuite) TestAHandoffWritesTheDataKeyVersionOfItsSeal() {
	created := s.attempt(s.connection("acme-app", nil), "the-state")

	s.Require().NoError(s.store.ConnectorAuthorizationAttempts.HandOff(s.ctx, created.ID, created.AttemptSealed,
		[]byte("under the data key"), 1, new(1)))
	handedOff, err := s.store.ConnectorAuthorizationAttempts.GetByState(s.ctx, "the-state")
	s.Require().NoError(err)
	s.Equal(new(1), handedOff.AttemptDataKeyVersion)
	s.Require().NoError(s.store.ConnectorAuthorizationAttempts.HandOff(s.ctx, created.ID, handedOff.AttemptSealed,
		[]byte("under the router's key"), 1, nil))

	consumed, err := s.store.ConnectorAuthorizationAttempts.Consume(s.ctx, "the-state")
	s.Require().NoError(err)
	s.Nil(consumed.AttemptDataKeyVersion)
	s.Equal([]byte("under the router's key"), consumed.AttemptSealed)
}

func (s *StoreSuite) TestAnAttemptInsertedUnderADataKeyKeepsItsVersion() {
	connection := s.connection("acme-app", nil)
	attempt := &ConnectorAuthorizationAttempt{ID: newID(), CustomerID: connection.CustomerID, ConnectionID: connection.ID,
		Kind: AttemptConsent, StateHash: AuthorizationStateHash("the-state"), AttemptSealed: []byte("sealed attempt"),
		KEKVersion: 1, AttemptDataKeyVersion: new(3), ExpiresAt: time.Now().Add(10 * time.Minute)}
	s.Require().NoError(s.store.ConnectorAuthorizationAttempts.Insert(s.ctx, attempt))

	found, err := s.store.ConnectorAuthorizationAttempts.Get(s.ctx, attempt.ID)

	s.Require().NoError(err)
	s.Equal(new(3), found.AttemptDataKeyVersion)
}

func (s *StoreSuite) TestAnExpiredAttemptCannotBeHandedOff() {
	created := s.attempt(s.connection("acme-app", nil), "the-state")
	s.expire(created.ID)

	err := s.store.ConnectorAuthorizationAttempts.HandOff(s.ctx, created.ID, created.AttemptSealed, []byte("handed off"), 1, nil)

	s.ErrorIs(err, ErrNoAuthorizationAttempt)
}

func (s *StoreSuite) TestAConsumedAttemptCannotBeHandedOff() {
	created := s.attempt(s.connection("acme-app", nil), "the-state")
	_, err := s.store.ConnectorAuthorizationAttempts.Consume(s.ctx, "the-state")
	s.Require().NoError(err)

	err = s.store.ConnectorAuthorizationAttempts.HandOff(s.ctx, created.ID, created.AttemptSealed, []byte("handed off"), 1, nil)

	s.ErrorIs(err, ErrNoAuthorizationAttempt)
}

func (s *StoreSuite) TestADeletedConnectionsAttemptCannotBeHandedOff() {
	connection := s.connection("acme-app", nil)
	created := s.attempt(connection, "the-state")
	s.Require().NoError(s.store.ConnectorConnections.Delete(s.ctx, "acme-app", connection.ID))

	err := s.store.ConnectorAuthorizationAttempts.HandOff(s.ctx, created.ID, created.AttemptSealed, []byte("handed off"), 1, nil)

	s.ErrorIs(err, ErrNoAuthorizationAttempt)
}

func (s *StoreSuite) TestHandoffsRacingFromOneReadReplaceTheBlobExactlyOnce() {
	created := s.attempt(s.connection("acme-app", nil), "raced-state")

	// As TestCallbacksRacingWithOneStateConsumeItExactlyOnce: a router and a pool per
	// handoff, so the updates overlap in Postgres.
	const handoffs = 16
	routers := make([]*Store, handoffs)
	for i := range routers {
		router, err := s.openRouter()
		s.Require().NoError(err)
		s.T().Cleanup(func() { router.Close() })
		s.Require().NoError(router.Ping(s.ctx))
		routers[i] = router
	}
	errs := make([]error, handoffs)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, router := range routers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = router.ConnectorAuthorizationAttempts.HandOff(s.ctx, created.ID, created.AttemptSealed, []byte("handed off "+newID()), 1, nil)
		}()
	}
	close(start)
	wg.Wait()

	won := 0
	for _, err := range errs {
		if err == nil {
			won++
			continue
		}
		s.True(errors.Is(err, ErrNoAuthorizationAttempt), "a handoff that loses is told the attempt is handed off: %v", err)
	}
	s.Equal(1, won)
}

func (s *StoreSuite) TestConnectorAuthorizationAttemptQueryBudgets() {
	connection := s.connection("acme-app", nil)
	for i := range 30 {
		s.expire(s.attempt(connection, "expired-"+strconv.Itoa(i)).ID)
	}

	s.Equal(3, s.countQueries(func() { s.attempt(connection, "consume") }), "Insert")
	handed := s.attempt(connection, "hand-off")
	s.Equal(1, s.countQueries(func() {
		_, err := s.store.ConnectorAuthorizationAttempts.GetByState(s.ctx, "hand-off")
		s.Require().NoError(err)
	}), "GetByState")
	s.Equal(1, s.countQueries(func() {
		_, err := s.store.ConnectorAuthorizationAttempts.Get(s.ctx, handed.ID)
		s.Require().NoError(err)
	}), "Get")
	s.Equal(1, s.countQueries(func() {
		s.Require().NoError(s.store.ConnectorAuthorizationAttempts.HandOff(s.ctx, handed.ID, handed.AttemptSealed, []byte("next"), 1, nil))
	}), "HandOff")
	s.Equal(1, s.countQueries(func() {
		_, err := s.store.ConnectorAuthorizationAttempts.Consume(s.ctx, "consume")
		s.Require().NoError(err)
	}), "Consume")
}

// TestAHeldGrantIsReadAndTakenOnlyWhileItsAttemptIsConsumedAndLive: an open attempt has no held
// grant yet, a consumed one holds it until it is taken, expires or loses its connection.
func (s *StoreSuite) TestAHeldGrantIsReadAndTakenOnlyWhileItsAttemptIsConsumedAndLive() {
	attempts := s.store.ConnectorAuthorizationAttempts
	connection := s.connection("acme-app", nil)
	open := s.attempt(connection, "open-state")
	held, expired, deleted := s.consumed(connection, "held-state"), s.consumed(connection, "expired-state"),
		s.consumed(s.connection("acme-app", nil), "deleted-state")
	s.expire(expired.ID)
	s.Require().NoError(s.store.ConnectorConnections.Delete(s.ctx, "acme-app", deleted.ConnectionID))

	for _, refused := range []ConnectorAuthorizationAttempt{open, expired, deleted} {
		_, err := attempts.GetConsumed(s.ctx, refused.ID)
		s.ErrorIs(err, ErrNoAuthorizationAttempt, refused.StateHash)
		s.ErrorIs(attempts.Hold(s.ctx, refused.ID, refused.AttemptSealed, []byte("held"), 1, nil), ErrNoAuthorizationAttempt)
		s.ErrorIs(attempts.Take(s.ctx, refused.ID, refused.AttemptSealed), ErrNoAuthorizationAttempt)
	}
	s.ErrorIs(attempts.Hold(s.ctx, held.ID, []byte("another blob"), []byte("held"), 1, nil), ErrNoAuthorizationAttempt)
	s.Require().NoError(attempts.Hold(s.ctx, held.ID, held.AttemptSealed, []byte("held"), 1, nil))
	read, err := attempts.GetConsumed(s.ctx, held.ID)
	s.Require().NoError(err)
	s.Equal([]byte("held"), read.AttemptSealed)
	s.ErrorIs(attempts.Take(s.ctx, held.ID, held.AttemptSealed), ErrNoAuthorizationAttempt, "the blob it read was replaced")
	s.Require().NoError(attempts.Take(s.ctx, held.ID, read.AttemptSealed))
	_, err = attempts.GetConsumed(s.ctx, held.ID)
	s.ErrorIs(err, ErrNoAuthorizationAttempt, "a taken grant is gone")
}

func (s *StoreSuite) TestConfirmationsRacingFromOneReadTakeTheGrantExactlyOnce() {
	held := s.consumed(s.connection("acme-app", nil), "raced-state")

	const confirmations = 16
	errs := make([]error, confirmations)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			<-start
			errs[i] = s.store.ConnectorAuthorizationAttempts.Take(s.ctx, held.ID, held.AttemptSealed)
		})
	}
	close(start)
	wg.Wait()

	won := 0
	for _, err := range errs {
		if err == nil {
			won++
			continue
		}
		s.ErrorIs(err, ErrNoAuthorizationAttempt)
	}
	s.Equal(1, won)
}

// A held grant lives no longer than its attempt: the prune deletes every expired attempt, of every app, held or
// not, and keeps each attempt that has not expired.
func (s *StoreSuite) TestAPruneDeletesEveryExpiredAttemptAndKeepsTheLiveOnes() {
	attempts := s.store.ConnectorAuthorizationAttempts
	held := s.consumed(s.connection("acme-app", nil), "expired-held-state")
	s.Require().NoError(attempts.Hold(s.ctx, held.ID, held.AttemptSealed, []byte("held"), 1, nil))
	open := s.attempt(s.connection("beta-app", nil), "expired-open-state")
	live := s.consumed(s.connection("acme-app", nil), "live-held-state")
	s.expire(held.ID)
	s.expire(open.ID)

	removed, err := attempts.Prune(s.ctx)

	s.Require().NoError(err)
	s.Equal(int64(2), removed)
	s.False(s.attemptStored(held.ID), "an expired held grant is gone")
	s.False(s.attemptStored(open.ID), "another app's expired attempt is gone")
	_, err = attempts.GetConsumed(s.ctx, live.ID)
	s.NoError(err, "a live attempt stays")
}

// A backlog of expired attempts larger than one statement's batch is deleted whole, and the count says so.
func (s *StoreSuite) TestAPruneDeletesABacklogOfMoreThanOneBatch() {
	attempts := s.store.ConnectorAuthorizationAttempts
	s.inSmallBatches()
	var expired []string
	for _, state := range []string{"backlog-1", "backlog-2", "backlog-3"} {
		expired = append(expired, s.consumed(s.connection("acme-app", nil), state).ID)
	}
	live := s.consumed(s.connection("acme-app", nil), "backlog-live")
	for _, id := range expired {
		s.expire(id)
	}

	removed, err := attempts.Prune(s.ctx)

	s.Require().NoError(err)
	s.Equal(int64(3), removed)
	for _, id := range expired {
		s.False(s.attemptStored(id), "every expired attempt is gone, not only the first batch")
	}
	s.True(s.attemptStored(live.ID))
}

// A confirmation of an expired consent deletes it, but only its own app's and only once it expired.
func (s *StoreSuite) TestDeleteExpiredDeletesOnlyTheAppsOwnExpiredAttempt() {
	attempts := s.store.ConnectorAuthorizationAttempts
	expired, live := s.consumed(s.connection("acme-app", nil), "expired-state"), s.consumed(s.connection("acme-app", nil), "live-state")
	sibling := s.consumed(s.connection("acme-app", nil), "sibling-state")
	s.expire(expired.ID)
	s.expire(sibling.ID)

	s.Require().NoError(attempts.DeleteExpired(s.ctx, "beta-app", expired.ID))
	s.True(s.attemptStored(expired.ID), "another app does not delete it")
	s.Require().NoError(attempts.DeleteExpired(s.ctx, "acme-app", live.ID))
	s.True(s.attemptStored(live.ID), "an attempt that has not expired stays")
	s.Require().NoError(attempts.DeleteExpired(s.ctx, "acme-app", expired.ID))
	s.False(s.attemptStored(expired.ID))
	s.True(s.attemptStored(sibling.ID), "only the attempt named is deleted")
}

// attemptStored reports whether the row of attempt id is in the table, whatever its state.
func (s *StoreSuite) attemptStored(id string) bool {
	var stored int
	s.Require().NoError(s.store.GlobalDB().QueryRowContext(s.ctx,
		"SELECT count(*) FROM connector_authorization_attempts WHERE id = ?", id).Scan(&stored))
	return stored == 1
}

// consumed stores an attempt under state and consumes it, as a callback does.
func (s *StoreSuite) consumed(connection ConnectorConnection, state string) ConnectorAuthorizationAttempt {
	created := s.attempt(connection, state)
	_, err := s.store.ConnectorAuthorizationAttempts.Consume(s.ctx, state)
	s.Require().NoError(err)
	return created
}
