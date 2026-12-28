//go:build integration

package storetest_test

import (
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store/storetest"
)

type seededExampleSuite struct {
	storetest.SeededSuite
}

func TestSeededSuite(t *testing.T) {
	storetest.RunParallel(t, "st_seeded", 2, func() *seededExampleSuite { return new(seededExampleSuite) })
}

func (s *seededExampleSuite) TestSeedRowsArePreloadedAndReadOnlyLeavesDirtyTableEmpty() {
	seed := s.Seed()

	app, err := s.Store.Apps.Get(s.Ctx, seed.App.ID)
	s.Require().NoError(err)
	s.Equal(seed.App.Name, app.Name)
	s.Equal(seed.Org.ID, app.OrganizationID)

	voice, err := s.Store.AgentConfigs.Get(s.Ctx, seed.App.ID, seed.VoiceAgent.ID)
	s.Require().NoError(err)
	s.Equal(seed.VoiceAgent.Name, voice.Name)

	text, err := s.Store.AgentConfigs.Get(s.Ctx, seed.App.ID, seed.TextAgent.ID)
	s.Require().NoError(err)
	s.Equal(seed.TextAgent.Name, text.Name)

	var dirtyCount int
	err = s.Store.GlobalDB().QueryRowContext(s.Ctx, "SELECT count(*) FROM _test_meta.dirty").Scan(&dirtyCount)
	s.Require().NoError(err)
	s.Zero(dirtyCount, "read-only test against seeded rows should not dirty any table")
}

func (s *seededExampleSuite) TestChildRowsAreCleanedWhileSeedRowsRemain() {
	seed := s.Seed()

	extra := &store.App{
		OrganizationID: seed.Org.ID,
		Name:           "ephemeral-app",
	}
	s.Require().NoError(s.Store.Apps.Insert(s.Ctx, extra))

	_, err := s.Store.Apps.Get(s.Ctx, extra.ID)
	s.Require().NoError(err)

	// Cleaning removes the test-owned row but preserves the frozen seed row in the same table.
	s.Require().NoError(storetest.Clean(s.Ctx, s.Store))

	_, err = s.Store.Apps.Get(s.Ctx, extra.ID)
	s.ErrorIs(err, store.ErrNoApp)

	stillThere, err := s.Store.Apps.Get(s.Ctx, seed.App.ID)
	s.Require().NoError(err)
	s.Equal(seed.App.Name, stillThere.Name)
}

func (s *seededExampleSuite) TestMutatingSeedRowIsRefusedByPostgresTrigger() {
	seed := s.Seed()

	_, err := s.Store.GlobalDB().ExecContext(s.Ctx,
		"UPDATE public.apps SET name = 'hijacked' WHERE id = ?", seed.App.ID)
	s.Require().Error(err)
	s.Contains(err.Error(), "immutable test seed row")

	_, err = s.Store.GlobalDB().ExecContext(s.Ctx,
		"DELETE FROM public.apps WHERE id = ?", seed.App.ID)
	s.Require().Error(err)
	s.Contains(err.Error(), "immutable test seed row")

	_, err = s.Store.GlobalDB().ExecContext(s.Ctx,
		"DELETE FROM public.users WHERE customer_id = ? AND id = ?", seed.User.CustomerID, seed.User.ID)
	s.Require().Error(err)
	s.Contains(err.Error(), "immutable test seed row")

	_, err = s.Store.GlobalDB().ExecContext(s.Ctx, "TRUNCATE public.apps CASCADE")
	s.Require().Error(err)
	s.Contains(err.Error(), "TRUNCATE is forbidden")
}

func (s *seededExampleSuite) TestMutatingGoSeedCopyDoesNotAffectNextCall() {
	first := s.Seed()
	first.App.Name = "mutated-in-memory"
	first.VoiceAgent.Name = "mutated-agent"

	second := s.Seed()
	s.Equal("seed-app", second.App.Name)
	s.Equal("seed-voice-agent", second.VoiceAgent.Name)
}

type plainExampleSuite struct {
	storetest.Suite
}

func TestPlainSuite(t *testing.T) {
	storetest.RunParallel(t, "st_plain", 2, func() *plainExampleSuite { return new(plainExampleSuite) })
}

func (s *plainExampleSuite) TestEmptyDatabaseCleansWrittenRowsBetweenTests() {
	org := &store.Organization{Name: "plain-org"}
	s.Require().NoError(s.Store.Organizations.Insert(s.Ctx, org))
	app := &store.App{OrganizationID: org.ID, Name: "plain-app"}
	s.Require().NoError(s.Store.Apps.Insert(s.Ctx, app))

	_, err := s.Store.Apps.Get(s.Ctx, app.ID)
	s.Require().NoError(err)

	s.Require().NoError(storetest.Clean(s.Ctx, s.Store))
	s.CleanRedis()

	_, err = s.Store.Apps.Get(s.Ctx, app.ID)
	s.ErrorIs(err, store.ErrNoApp)
}

func (s *plainExampleSuite) TestRedisPrefixIsUniquePerWorker() {
	s.NotEmpty(s.RedisPrefix)
	s.True(len(s.RedisPrefix) > 8)
}

type shardedExampleSuite struct {
	storetest.ShardedSuite
}

func TestShardedSuite(t *testing.T) {
	storetest.RunParallel(t, "st_sharded", 2, func() *shardedExampleSuite { return new(shardedExampleSuite) })
}

func (s *shardedExampleSuite) TestShardsShareGlobalAndIsolateShardTables() {
	org := &store.Organization{Name: "shared-org"}
	s.Require().NoError(s.Store.Organizations.Insert(s.Ctx, org))
	app := &store.App{OrganizationID: org.ID, Name: "shared-app"}
	s.Require().NoError(s.Store.Apps.Insert(s.Ctx, app))

	// Global table is visible from the peer shard.
	got, err := s.Other.Apps.Get(s.Ctx, app.ID)
	s.Require().NoError(err)
	s.Equal(app.Name, got.Name)

	// Shard table is isolated to the shard that wrote it.
	session := &store.AgentSession{
		ID:         "sess-1",
		CustomerID: app.ID,
		CreatedAt:  s.Base,
		UpdatedAt:  s.Base,
	}
	s.Require().NoError(s.Store.Sessions.Upsert(s.Ctx, session))

	_, err = s.Store.Sessions.Get(s.Ctx, app.ID, "sess-1")
	s.Require().NoError(err)

	_, err = s.Other.Sessions.Get(s.Ctx, app.ID, "sess-1")
	s.Error(err)
}
