//go:build integration

package llmrouter

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/anthropic"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy/policytest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

// claudeServer is the Messages API, answering every request with a short answer and keeping the
// max_tokens each one was sent with.
type claudeServer struct {
	*httptest.Server
	mu   sync.Mutex
	caps []float64
}

func newClaudeServer(t *testing.T) *claudeServer {
	server := &claudeServer{}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MaxTokens float64 `json:"max_tokens"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		server.mu.Lock()
		server.caps = append(server.caps, body.MaxTokens)
		server.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, claudeAnswer("hi", 1, 1))
	}))
	t.Cleanup(server.Close)
	return server
}

func (c *claudeServer) sentCaps() []float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]float64(nil), c.caps...)
}

// trialOwner is an app of an organization with trial credit micros and no paid credit, once the
// enforcer has read it.
func trialOwner(t *testing.T, money *policytest.Money, micros int64) routing.Owner {
	owner := money.Owner(t, 0)
	money.Usage.Trial(t, owner.Attribution.OrganizationID, micros)
	require.Eventually(t, func() bool { return money.Spend(t, owner) == nil }, 5*time.Second, 5*time.Millisecond,
		"the trial credit is read")
	return owner
}

// pricedSession is a session over provider, priced as price, admitting and reserving for owner
// through the real enforcer.
func pricedSession(t *testing.T, money *policytest.Money, owner routing.Owner, provider Provider, price routing.Price) *Session {
	config := routing.ProviderConfig{Provider: "stub", Model: "reserved", Price: price}
	prices, err := routing.Prices(routing.Config{routing.LLM: {Providers: []routing.ProviderConfig{config}}}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	session := newSession(provider, config, owner, money.Recorder(routing.LLM, prices), nil)
	session.admit = money.Enforcer.Admit
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func claude(t *testing.T, server *claudeServer) Provider {
	provider, err := Started(anthropic.New(anthropic.Options{Model: "claude-opus-5", APIKey: "test", BaseURL: server.URL}))
	require.NoError(t, err)
	return provider
}

// A million output tokens cost $1: 6,000 micros of trial credit pay for the 4,096 tokens held
// for a response with no cap, and not for the 64,000 Claude is sent.
func TestAnUncappedClaudeResponseIsReservedForTheCapItIsSent(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := trialOwner(t, money, 6_000)
	server := newClaudeServer(t)
	session := pricedSession(t, money, owner, claude(t, server), routing.Price{PerMillionOutputTokens: 1})

	_, err := session.Create(context.Background(), llm.ResponseParams{ID: "r1", Input: prompt()})
	require.ErrorIs(t, err, policy.ErrNoCredits, "64,000 tokens cost more than the trial credit")
	require.Empty(t, server.sentCaps(), "Claude is never asked")

	stream, err := session.Create(context.Background(), llm.ResponseParams{ID: "r2", Input: prompt(), MaxOutputTokens: 5_000})
	require.NoError(t, err, "a cap the credit covers is admitted")
	require.Equal(t, "hi", drain(stream).OutputText)
	require.Equal(t, []float64{5_000}, server.sentCaps())
}

// A provider that says nothing of what it sends is still reserved for 4,096 output tokens.
func TestAnUncappedResponseOfAnotherProviderIsReservedAsBefore(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := trialOwner(t, money, 6_000)
	provider := newStubLLM()
	session := pricedSession(t, money, owner, provider, routing.Price{PerMillionOutputTokens: 1})

	_, err := session.Create(context.Background(), llm.ResponseParams{ID: "r1", Input: prompt()})
	require.NoError(t, err)
	require.Len(t, provider.asked, 1)

	_, err = session.Create(context.Background(), llm.ResponseParams{ID: "r2", Input: prompt()})
	require.ErrorIs(t, err, policy.ErrNoCredits, "a second 4,096 tokens held does not fit beside the first")
}

// Claude may write the whole prompt to its cache, at the write rate, though the input rate here
// is zero: 10,000 tokens written cost 10,000 micros, more than the 5,000 of trial credit.
func TestAPromptClaudeMayWriteToItsCacheIsReservedAtTheWriteRate(t *testing.T) {
	money := policytest.Start(t, "llmrouter_billed")
	owner := trialOwner(t, money, 5_000)
	server := newClaudeServer(t)
	session := pricedSession(t, money, owner, claude(t, server), routing.Price{PerMillionCacheWriteInputTokens: 1})
	params := llm.ResponseParams{ID: "r1", Instructions: strings.Repeat("abcd", 10_000), Input: prompt(), MaxOutputTokens: 16}

	_, err := session.Create(context.Background(), params)

	require.ErrorIs(t, err, policy.ErrNoCredits)
	require.Empty(t, server.sentCaps(), "Claude is never asked")
}
