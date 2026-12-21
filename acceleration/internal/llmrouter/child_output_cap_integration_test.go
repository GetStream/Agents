//go:build integration

package llmrouter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/anthropic"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/gemini"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/mistral"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/openai"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy/policytest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

// A per-request cap of 10,000,000 micros pays for more output than any model writes, so the
// cap fitted for the session's own model is that model's whole default: 64,000 tokens for
// Claude, 128,000 for GPT, 65,536 for Gemini.
const roomyRequestCap = 10_000_000

// refusing is a vendor that answers every request with a 404, so a session on it fails over.
func refusing(t *testing.T) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"no","type":"invalid_request_error","code":"model_not_found"}}`))
	}))
	t.Cleanup(server.Close)
	return server
}

// silent is a vendor that takes every request and says nothing until the request is given up
// or the test ends.
func silent(t *testing.T) *httptest.Server {
	ended := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-ended:
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(ended) })
	return server
}

// failsOver makes session ask child when its own model fails, as the router's fallback does.
func failsOver(session *Session, child Provider) {
	session.fallback = func(ctx context.Context, params llm.ResponseParams) (*llm.Stream, error) {
		return newSession(child, session.config, session.owner, session.recorder.(*routing.Recorder), nil).create(ctx, params)
	}
}

func gptAt(t *testing.T, server *httptest.Server) Provider {
	provider, err := Started(openai.New(openai.Options{Model: "gpt-6-luna", APIKey: "test", BaseURL: server.URL}))
	require.NoError(t, err)
	return provider
}

func geminiAt(t *testing.T, server *httptest.Server) Provider {
	provider, err := Started(gemini.New(gemini.Options{Model: "gemini-4-neon", APIKey: "test", BaseURL: server.URL}))
	require.NoError(t, err)
	return provider
}

func claudeAt(t *testing.T, server *httptest.Server) Provider {
	provider, err := Started(anthropic.New(anthropic.Options{Model: "claude-opus-5", APIKey: "test", BaseURL: server.URL}))
	require.NoError(t, err)
	return provider
}

func mistralAt(t *testing.T, server *httptest.Server) Provider {
	provider, err := Started(mistral.New(mistral.Options{Model: "mistral-medium-latest", APIKey: "test", BaseURL: server.URL}))
	require.NoError(t, err)
	return provider
}

// cappedOwner is a trial organization on a tier whose per-request cap pays for every model's
// whole default output.
func cappedOwner(t *testing.T, money *policytest.Money) routing.Owner {
	owner := trialOwner(t, money, 50_000_000)
	capRequests(t, money, owner, roomyRequestCap)
	return owner
}

func TestAClaudeFallbackOfAGPTSessionIsSentClaudesDefaultCap(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := cappedOwner(t, money)
	claudeVendor := newClaudeServer(t)
	session := pricedSession(t, money, owner, gptAt(t, refusing(t)), opusPrice)
	failsOver(session, claude(t, claudeVendor))

	created(t, session)

	require.Equal(t, []float64{64_000}, claudeVendor.sentCaps(), "the 128,000 fitted for GPT is not Claude's")
}

func TestAClaudeFallbackOfAFundedGPTSessionIsSentClaudesDefaultCap(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := money.Owner(t, 50_000_000)
	capRequests(t, money, owner, roomyRequestCap)
	claudeVendor := newClaudeServer(t)
	session := pricedSession(t, money, owner, gptAt(t, refusing(t)), opusPrice)
	failsOver(session, claude(t, claudeVendor))

	created(t, session)

	require.Equal(t, []float64{64_000}, claudeVendor.sentCaps())
}

func TestAChatCompletionsFallbackOfAGPTSessionIsSentNoCap(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := cappedOwner(t, money)
	chat := newCapVendor(t, "max_completion_tokens", chatAnswer)
	session := pricedSession(t, money, owner, gptAt(t, refusing(t)), opusPrice)
	failsOver(session, mistralAt(t, chat.Server))

	created(t, session)

	require.Equal(t, []any{nil}, chat.sentCaps())
}

func TestAGPTFallbackOfAClaudeSessionIsSentNoCap(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := cappedOwner(t, money)
	responses := newCapVendor(t, "max_output_tokens", responsesAnswer)
	session := pricedSession(t, money, owner, claudeAt(t, refusing(t)), opusPrice)
	failsOver(session, gptAt(t, responses.Server))

	created(t, session)

	require.Equal(t, []any{nil}, responses.sentCaps(), "the 64,000 fitted for Claude is not GPT's")
}

func TestAClaudeFallbackOfAGeminiSessionIsSentClaudesDefaultCap(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := cappedOwner(t, money)
	claudeVendor := newClaudeServer(t)
	session := pricedSession(t, money, owner, geminiAt(t, refusing(t)), opusPrice)
	failsOver(session, claude(t, claudeVendor))

	created(t, session)

	require.Equal(t, []float64{64_000}, claudeVendor.sentCaps(), "the 65,536 fitted for Gemini is not Claude's")
}

func TestAChatCompletionsFallbackOfAGeminiSessionIsSentNoCap(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := cappedOwner(t, money)
	chat := newCapVendor(t, "max_completion_tokens", chatAnswer)
	session := pricedSession(t, money, owner, geminiAt(t, refusing(t)), opusPrice)
	failsOver(session, mistralAt(t, chat.Server))

	created(t, session)

	require.Equal(t, []any{nil}, chat.sentCaps())
}

func TestAFallbackIsSentTheCapTheCallerSet(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := cappedOwner(t, money)
	claudeVendor := newClaudeServer(t)
	session := pricedSession(t, money, owner, gptAt(t, refusing(t)), opusPrice)
	failsOver(session, claude(t, claudeVendor))

	stream, err := session.Create(context.Background(), llm.ResponseParams{ID: "r1", Input: prompt(), MaxOutputTokens: 7_000})
	require.NoError(t, err)
	drain(stream)

	require.Equal(t, []float64{7_000}, claudeVendor.sentCaps())
}

// A model that ignores tools is passed over for the other candidates when a response offers
// them, so the candidate is the first model asked, before the session's own.
func TestAClaudeCandidateAskedBeforeAGPTSessionIsSentClaudesDefaultCap(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := cappedOwner(t, money)
	claudeVendor := newClaudeServer(t)
	gptVendor, _ := gpt(t)
	session := pricedSession(t, money, owner, gptVendor, opusPrice)
	session.config.IgnoresTools = true
	failsOver(session, claude(t, claudeVendor))

	stream, err := session.Create(context.Background(), llm.ResponseParams{ID: "r1", Input: prompt(),
		Tools: []llm.Tool{{Name: "transfer", Description: "Transfers the call", Parameters: map[string]any{"type": "object"}}}})
	require.NoError(t, err)
	drain(stream)

	require.Equal(t, []float64{64_000}, claudeVendor.sentCaps())
}

func TestAHedgeOfAGPTSessionIsSentClaudesDefaultCap(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := cappedOwner(t, money)
	claudeVendor := newClaudeServer(t)
	session := pricedSession(t, money, owner, gptAt(t, silent(t)), opusPrice)
	session.hedgeAfter = 20 * time.Millisecond
	session.hedge = func(context.Context, llm.ResponseParams) (*Session, error) {
		return newSession(claude(t, claudeVendor), session.config, session.owner, session.recorder.(*routing.Recorder), nil), nil
	}

	stream, err := session.Create(context.Background(), llm.ResponseParams{ID: "r1", Input: prompt(), Purpose: replyPurpose})
	require.NoError(t, err)
	drain(stream)

	require.Equal(t, []float64{64_000}, claudeVendor.sentCaps(), "the 128,000 fitted for GPT is not Claude's")
}
