package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/anthropic"
	"github.com/GetStream/Vision-Agents/acceleration/internal/options"
)

// A caller relaying a Messages API request, such as Claude Code's, gets its betas, thinking,
// context management, deferred tools and system turns to Claude as it asked.
func TestRespondCarriesTheCallersAnthropicFieldsToClaude(t *testing.T) {
	var decoded respond
	require.NoError(t, json.Unmarshal([]byte(`{"type":"respond","id":"r1",
		"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"Hello."},
			{"role":"user","content":"Review it."},{"role":"system","content":"Launch agents in parallel."}],
		"tools":[{"name":"later","description":"Loaded by tool search.","parameters":{"type":"object"},"defer_loading":true}],
		"anthropic_beta":["interleaved-thinking-2025-05-14","per-turn-control-2026-07-01"],
		"thinking":{"type":"adaptive"},
		"context_management":{"edits":[{"type":"clear_thinking_20251015","keep":"all"}]}
	}`), &decoded))
	params, err := decoded.params(options.LLM{})
	require.NoError(t, err)

	type request struct {
		header http.Header
		body   map[string]any
	}
	sent := make(chan request, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		sent <- request{header: r.Header.Clone(), body: body}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer server.Close()
	provider, err := anthropic.New(anthropic.Options{APIKey: "test", BaseURL: server.URL, Model: "claude-sonnet-5-5"})
	require.NoError(t, err)
	stream, err := provider.Create(t.Context(), params)
	require.NoError(t, err)
	_, _ = llm.Collect(stream)

	got := <-sent
	require.Equal(t, "interleaved-thinking-2025-05-14,per-turn-control-2026-07-01", strings.Join(got.header.Values("anthropic-beta"), ","))
	require.Equal(t, map[string]any{"type": "adaptive"}, got.body["thinking"])
	require.Equal(t, map[string]any{"edits": []any{map[string]any{"type": "clear_thinking_20251015", "keep": "all"}}}, got.body["context_management"])
	var roles []string
	for _, message := range got.body["messages"].([]any) {
		roles = append(roles, message.(map[string]any)["role"].(string))
	}
	require.Equal(t, []string{"user", "assistant", "user", "system"}, roles, "the caller's system turn stays one on Sonnet 5.5")
	require.Equal(t, true, got.body["tools"].([]any)[0].(map[string]any)["defer_loading"])
}
