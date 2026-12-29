//go:build integration

package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	getstream "github.com/GetStream/getstream-go/v5"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/agentmoderation/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation/chattest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/errcode"
	"github.com/GetStream/Vision-Agents/acceleration/internal/moderator"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type AgentModerationSuite struct {
	RouterSuite
}

func TestAgentModerationSuite(t *testing.T) {
	runSuite(t, new(AgentModerationSuite))
}

func (s *AgentModerationSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func activePolicy(key string, async bool) getstream.ConfigResponse {
	return getstream.ConfigResponse{
		Key:   key,
		Async: async,
		AiTextConfig: &getstream.AITextConfig{
			Enabled: getstream.PtrTo(true),
			Rules:   []getstream.BodyguardRule{{Action: getstream.PtrTo("bounce"), Label: "harassment"}},
		},
	}
}

func (s *AgentModerationSuite) TestConfigCRUDPatchAndSyncPreserveAndUpdateModeration() {
	own := s.giveApp(s.customerID(), 4242, "own-key")
	own.SetApp(chattest.App{ID: 4242, ModerationEnabled: true, AIModerationEnabled: getstream.PtrTo(true)})
	own.SetModerationConfigs([]getstream.ConfigResponse{activePolicy("chat:agent", false)})

	// Create with moderation: true.
	var created AgentConfig
	s.Require().Equal(http.StatusCreated, s.serverClient.do(http.MethodPost, "/v1/agents/configs", map[string]any{
		"name": "moderated-agent", "mode": "text", "moderation": true,
	}, &created))
	s.True(created.Moderation)

	// PUT without moderation preserves stored true.
	var updated AgentConfig
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/configs/"+created.Id, map[string]any{
		"name": "moderated-agent", "mode": "text",
	}, &updated))
	s.True(updated.Moderation)

	// PATCH sets moderation to false.
	var patched AgentConfig
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPatch, "/v1/agents/configs/"+created.Id, map[string]any{
		"moderation": false,
	}, &patched))
	s.False(patched.Moderation)

	// Sync with hash and moderation: true writes even if hash matches on next call when moderation differs.
	hash := s.utils.uuid()
	var synced SyncAgentResult
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/sync", map[string]any{
		"name": "moderated-agent", "hash": hash, "mode": "text", "moderation": true,
	}, &synced))
	s.False(synced.Unchanged)
	s.True(synced.Config.Moderation)
	s.Empty(synced.Warnings)

	// Same hash without moderation preserves stored true and is unchanged.
	var unchanged SyncAgentResult
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/sync", map[string]any{
		"name": "moderated-agent", "hash": hash, "mode": "text",
	}, &unchanged))
	s.True(unchanged.Unchanged)
	s.True(unchanged.Config.Moderation)
	s.Empty(unchanged.Warnings)

	// Same hash with moderation: false detects moderationDiffers and writes.
	var turnedOff SyncAgentResult
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/sync", map[string]any{
		"name": "moderated-agent", "hash": hash, "mode": "text", "moderation": false,
	}, &turnedOff))
	s.False(turnedOff.Unchanged)
	s.False(turnedOff.Config.Moderation)
	s.Require().NotEmpty(turnedOff.Warnings, "explicit chat:agent policy with moderation: false must warn")
	s.Contains(turnedOff.Warnings[0], "moderation: true")
}

func (s *AgentModerationSuite) TestSyncWarnsOnBothWriteAndUnchangedPathsWhenStreamModerationIsNotActive() {
	own := s.giveApp(s.customerID(), 4243, "own-key-2")
	own.SetApp(chattest.App{ID: 4243, ModerationEnabled: true, AIModerationEnabled: getstream.PtrTo(false)})
	own.SetModerationConfigs([]getstream.ConfigResponse{activePolicy("chat:agent", false)})

	hash := s.utils.uuid()
	var first SyncAgentResult
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/sync", map[string]any{
		"name": "warn-agent", "hash": hash, "mode": "text", "moderation": true,
	}, &first))
	s.False(first.Unchanged)
	s.Require().NotEmpty(first.Warnings)
	s.Contains(first.Warnings[0], "ai_moderation_enabled")

	// Unchanged-hash path must still emit the moderation warning.
	var second SyncAgentResult
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/sync", map[string]any{
		"name": "warn-agent", "hash": hash, "mode": "text", "moderation": true,
	}, &second))
	s.True(second.Unchanged)
	s.Require().NotEmpty(second.Warnings)
	s.Contains(second.Warnings[0], "ai_moderation_enabled")

	// Switching to an async active policy warns about async on unchanged sync.
	own.SetApp(chattest.App{ID: 4243, ModerationEnabled: true, AIModerationEnabled: getstream.PtrTo(true)})
	own.SetModerationConfigs([]getstream.ConfigResponse{activePolicy("chat:agent", true)})
	var third SyncAgentResult
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/sync", map[string]any{
		"name": "warn-agent", "hash": hash, "mode": "text", "moderation": true,
	}, &third))
	s.True(third.Unchanged)
	s.Require().NotEmpty(third.Warnings)
	s.Contains(third.Warnings[0], "async: true")
}

func (s *AgentModerationSuite) TestModerationStatusAndTestEndpoints() {
	own := s.giveApp(s.customerID(), 4244, "own-key-3")
	own.SetApp(chattest.App{ID: 4244, ModerationEnabled: true, AIModerationEnabled: getstream.PtrTo(true)})
	own.SetModerationConfigs([]getstream.ConfigResponse{activePolicy("chat:agent", false)})
	own.SetModerationCheck(func(body map[string]any) map[string]any {
		return map[string]any{
			"recommended_action": "bounce",
			"status":             "completed",
			"item": map[string]any{
				"config_key": "chat:agent",
				"flags":      []map[string]any{{"labels": []string{"harassment"}}},
			},
		}
	})

	var cfg AgentConfig
	s.Require().Equal(http.StatusCreated, s.serverClient.do(http.MethodPost, "/v1/agents/configs", map[string]any{
		"name": "status-agent", "mode": "text", "moderation": true,
	}, &cfg))

	// GET status
	var status payload.AgentModerationStatus
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/configs/"+cfg.Id+"/moderation/status", nil, &status))
	s.True(status.Enabled)
	s.True(status.Active)
	s.Equal("chat:agent", status.PolicyKey)
	s.Equal([]string{"ai_text"}, status.Engines)
	s.False(status.Async)
	s.Empty(status.Warnings)
	s.Equal(moderator.ReasonActive, status.Reason)

	// POST test with empty body (uses canonical default test phrase)
	var tested payload.TestAgentModerationResult
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/configs/"+cfg.Id+"/moderation/test", map[string]any{}, &tested))
	s.True(tested.Active)
	s.Equal("chat:agent", tested.PolicyKey)
	s.Equal("bounce", tested.Action)
	s.Equal([]string{"harassment"}, tested.Labels)
	s.Equal(moderator.ReasonActive, tested.Reason)

	// POST test with explicit text
	var testedCustom payload.TestAgentModerationResult
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/configs/"+cfg.Id+"/moderation/test", map[string]any{
		"text": "custom probe phrase",
	}, &testedCustom))
	s.Equal("bounce", testedCustom.Action)

	// Unknown config returns 404 not_found.
	st, detail := s.serverClient.failureDetail(http.MethodGet, "/v1/agents/configs/does-not-exist/moderation/status", nil)
	s.Equal(http.StatusNotFound, st)
	s.Equal(errcode.NotFound, detail.Code)
	st, detail = s.serverClient.failureDetail(http.MethodPost, "/v1/agents/configs/does-not-exist/moderation/test", map[string]any{})
	s.Equal(http.StatusNotFound, st)
	s.Equal(errcode.NotFound, detail.Code)

	// End-user client device is refused with 403 server_side_only.
	st, detail = s.client.failureDetail(http.MethodGet, "/v1/agents/configs/"+cfg.Id+"/moderation/status", nil)
	s.Equal(http.StatusForbidden, st)
	s.Equal(codeServerSideOnly, detail.Code)
	st, detail = s.client.failureDetail(http.MethodPost, "/v1/agents/configs/"+cfg.Id+"/moderation/test", map[string]any{})
	s.Equal(http.StatusForbidden, st)
	s.Equal(codeServerSideOnly, detail.Code)
}

func (s *AgentModerationSuite) TestModerationBlockedFrameAndDeveloperLogAreEmitted() {
	frame, ok := toSessionFrame(conversation.ModerationBlocked{
		CID:       "agent:sess-1",
		MessageID: "msg-1",
		CommandID: "req-1",
		Role:      "assistant",
		Action:    "bounce",
		Labels:    []string{"toxicity"},
	})
	s.Require().True(ok)
	s.Equal("moderation_blocked", frame["type"])
	s.Equal("agent:sess-1", frame["conversation_id"])
	s.Equal("msg-1", frame["message_id"])
	s.Equal("req-1", frame["request_id"])
	s.Equal("assistant", frame["role"])
	s.Equal("bounce", frame["action"])
	s.Equal([]string{"toxicity"}, frame["labels"])

	// End-to-end session with moderation: true and Stream Chat bouncing the user message records an agent_logs row.
	own := s.giveApp(s.customerID(), 4245, "own-key-4")
	own.SetModeration(func(text string, force bool) (string, []string) {
		if force && text == "bounce me" {
			return "bounce", []string{"harassment"}
		}
		return "keep", nil
	})
	var cfg AgentConfig
	s.Require().Equal(http.StatusCreated, s.serverClient.do(http.MethodPost, "/v1/agents/configs", map[string]any{
		"name": "log-mod-agent", "mode": "text", "moderation": true,
	}, &cfg))

	opened := s.serverClient.createSession(CreateSessionRequest{ConfigId: &cfg.Id})
	var receipt CommandReceipt
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/sessions/"+opened.Id+"/respond", map[string]any{
		"text": "bounce me", "request_id": "req-bounce-log",
	}, &receipt))
	s.Equal("failed", receipt.State)
	s.Empty(receipt.AssistantMessageId)

	var blockedLogID int64
	s.Require().Eventually(func() bool {
		rows, err := s.store.AgentLogs.Select(context.Background(), s.customerID(), store.AgentLogFilter{
			SessionID: opened.Id, Limit: 50,
		})
		if err != nil {
			return false
		}
		for _, row := range rows {
			if row.EventType == "moderation_blocked" {
				blockedLogID = row.ID
				return true
			}
		}
		return false
	}, 5*time.Second, 20*time.Millisecond)

	logged, err := s.store.AgentLogs.Get(context.Background(), s.customerID(), blockedLogID)
	s.Require().NoError(err)
	s.Equal("warn", logged.Severity)
	s.Equal("system", logged.Source)
	s.Equal("user", logged.Details["role"])
	s.Equal("bounce", logged.Details["action"])
	s.Equal("harassment", logged.Details["labels"])
	s.Equal("req-bounce-log", logged.Details["message_id"])
	s.Equal("req-bounce-log", logged.Details["request_id"])
}
