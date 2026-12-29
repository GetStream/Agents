//go:build integration

package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// PlaygroundRetentionSuite proves that unowned playground/CLI test sessions delete their
// router-created Stream Chat transcript channel on DeleteSession and within 24 hours on
// abnormal exit, while owned `--user` test sessions and normal sessions keep their channels.
type PlaygroundRetentionSuite struct {
	RouterSuite
}

func TestPlaygroundRetentionSuite(t *testing.T) {
	runSuite(t, new(PlaygroundRetentionSuite))
}

func (s *PlaygroundRetentionSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *PlaygroundRetentionSuite) textConfig() store.AgentConfig {
	cfg := store.AgentConfig{
		CustomerID: s.customerID(), Name: "playground-ret-" + s.utils.uuid(), Mode: store.AgentModeText,
		Models: store.AgentModels{LLM: "recites/recites-model"},
	}
	s.Require().NoError(s.store.AgentConfigs.Insert(context.Background(), &cfg))
	return cfg
}

func (s *PlaygroundRetentionSuite) TestDeletingAnUnownedPlaygroundSessionDeletesItsChatChannel() {
	cfg := s.textConfig()
	opened := s.serverClient.createSession(CreateSessionRequest{
		ConfigId: &cfg.ID,
		Custom:   &map[string]any{"origin": store.PlaygroundOrigin, "test": map[string]any{"started_from": "cli"}},
	})
	s.Require().NotNil(opened.ConversationId)
	s.Require().True(s.chat.HasChannel(*opened.ConversationId))
	s.Require().NoError(s.manager.FlushRecords(context.Background()))

	s.serverClient.deleteSession(opened.Id)

	s.False(s.stored(opened.Id), "the session row must be deleted")
	s.False(s.chat.HasChannel(*opened.ConversationId), "unowned playground DeleteSession must delete the router-created Chat channel")
}

func (s *PlaygroundRetentionSuite) TestDeletingAnOwnedPlaygroundSessionKeepsItsChatChannel() {
	cfg := s.textConfig()
	alice := s.client
	opened := alice.createSession(CreateSessionRequest{
		ConfigId: &cfg.ID,
		Custom:   &map[string]any{"origin": store.PlaygroundOrigin, "test": map[string]any{"started_from": "cli"}},
	})
	s.Require().NotNil(opened.ConversationId)
	s.Require().True(s.chat.HasChannel(*opened.ConversationId))
	s.Require().NoError(s.manager.FlushRecords(context.Background()))

	alice.deleteSession(opened.Id)

	s.False(s.stored(opened.Id))
	s.True(s.chat.HasChannel(*opened.ConversationId), "owned playground sessions (--user) stay on normal retention and keep their Chat channel")
}

func (s *PlaygroundRetentionSuite) TestDeletingANormalUnownedSessionKeepsItsChatChannel() {
	cfg := s.textConfig()
	opened := s.serverClient.createSession(CreateSessionRequest{ConfigId: &cfg.ID})
	s.Require().NotNil(opened.ConversationId)
	s.Require().True(s.chat.HasChannel(*opened.ConversationId))
	s.Require().NoError(s.manager.FlushRecords(context.Background()))

	s.serverClient.deleteSession(opened.Id)

	s.False(s.stored(opened.Id))
	s.True(s.chat.HasChannel(*opened.ConversationId), "non-playground sessions must keep their Chat channel on DeleteSession")
}

func (s *PlaygroundRetentionSuite) TestPrunePlaygroundSessionsCleansExpiredUnownedRunsAndRetriesOnChatFailure() {
	cfg := s.textConfig()
	ageRow := func(id string, age time.Duration) {
		ts := time.Now().UTC().Add(-age)
		_, err := s.store.ShardDB().NewUpdate().Table("agent_sessions").
			Set("created_at = ?, closed_at = ?, last_response_at = NULL", ts, ts).
			Where("id = ?", id).Exec(context.Background())
		s.Require().NoError(err)
	}

	// 1. Expired unowned playground session (30h old) -> must be pruned (Chat channel + Postgres row).
	expired := s.serverClient.createSession(CreateSessionRequest{
		ConfigId: &cfg.ID,
		Custom:   &map[string]any{"origin": store.PlaygroundOrigin},
	})
	s.stopped(expired.Id)
	ageRow(expired.Id, 30*time.Hour)

	// 2. Recent unowned playground session (2h old) -> must stay.
	recent := s.serverClient.createSession(CreateSessionRequest{
		ConfigId: &cfg.ID,
		Custom:   &map[string]any{"origin": store.PlaygroundOrigin},
	})
	s.stopped(recent.Id)
	ageRow(recent.Id, 2*time.Hour)

	// 3. Owned playground session (30h old, --user alice) -> must stay on normal 90d retention.
	alice := s.client
	owned := alice.createSession(CreateSessionRequest{
		ConfigId: &cfg.ID,
		Custom:   &map[string]any{"origin": store.PlaygroundOrigin},
	})
	s.stopped(owned.Id)
	ageRow(owned.Id, 30*time.Hour)

	// 4. Normal unowned backend session (30h old) -> must stay on normal 90d retention.
	normal := s.serverClient.createSession(CreateSessionRequest{ConfigId: &cfg.ID})
	s.stopped(normal.Id)
	ageRow(normal.Id, 30*time.Hour)

	s.T().Cleanup(func() {
		for _, id := range []string{expired.Id, recent.Id, owned.Id, normal.Id} {
			_ = s.store.Sessions.Delete(context.Background(), s.customerID(), id)
		}
	})

	// Transient Chat 500 on channel delete keeps the expired playground row so the next sweep retries without orphaning.
	s.chat.FailWith(http.MethodDelete, "/channels/agent/"+expired.Id, http.StatusInternalServerError)
	_, err := s.manager.PrunePlaygroundSessions(context.Background(), time.Now().UTC())
	s.Error(err)
	s.True(s.stored(expired.Id), "transient Chat error must keep the row so the channel is not orphaned")
	s.True(s.chat.HasChannel(*expired.ConversationId))

	// Clear the failure and sweep again: expired unowned playground session + channel are removed; all others remain.
	s.chat.FailWith(http.MethodDelete, "/channels/agent/"+expired.Id, 0)
	pruned, err := s.manager.PrunePlaygroundSessions(context.Background(), time.Now().UTC())
	s.Require().NoError(err)
	s.GreaterOrEqual(pruned, 1)
	s.False(s.stored(expired.Id))
	s.False(s.chat.HasChannel(*expired.ConversationId))

	s.True(s.stored(recent.Id))
	s.True(s.chat.HasChannel(*recent.ConversationId))
	s.True(s.stored(owned.Id))
	s.True(s.chat.HasChannel(*owned.ConversationId))
	s.True(s.stored(normal.Id))
	s.True(s.chat.HasChannel(*normal.ConversationId))
	s.Equal(24*time.Hour, session.PlaygroundRetention)
}
