package subquadratic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
)

func stubServer(t *testing.T) (*httptest.Server, chan map[string]any) {
	t.Helper()
	sent := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		sent <- body
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"r\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	return server, sent
}

func TestCredentialsComeFromTheEnvironmentWhenNotGiven(t *testing.T) {
	t.Setenv(apiKeyEnvVar, "")
	_, err := New(Options{})
	require.ErrorContains(t, err, apiKeyEnvVar+" is required")

	t.Setenv(apiKeyEnvVar, "from-env")
	provider, err := New(Options{})
	require.NoError(t, err)
	defer provider.Close()
	require.Equal(t, ProviderName, provider.Provider())
	require.Equal(t, defaultModel, provider.Model())
}

func TestTheDefaultModelIsSent(t *testing.T) {
	server, sent := stubServer(t)
	provider, err := New(Options{APIKey: "test", BaseURL: server.URL})
	require.NoError(t, err)
	defer provider.Close()

	stream, err := provider.Create(t.Context(), llm.ResponseParams{Input: []llm.Message{{Role: llm.User, Content: "hi"}}})
	require.NoError(t, err)
	response, err := llm.Collect(stream)
	require.NoError(t, err)

	require.Equal(t, "hi", response.OutputText)
	body := <-sent
	require.Equal(t, "subq-savant-1.5", body["model"])
}

func TestTheBaseURLComesFromTheEnvironment(t *testing.T) {
	server, sent := stubServer(t)
	t.Setenv(baseURLEnvVar, server.URL)

	provider, err := New(Options{APIKey: "test"})
	require.NoError(t, err)
	defer provider.Close()

	stream, err := provider.Create(t.Context(), llm.ResponseParams{Input: []llm.Message{{Role: llm.User, Content: "hi"}}})
	require.NoError(t, err)
	_, err = llm.Collect(stream)
	require.NoError(t, err)
	require.Equal(t, "subq-savant-1.5", (<-sent)["model"])
}

func TestReasoningIsRefusedBeforeItIsSent(t *testing.T) {
	server, sent := stubServer(t)
	provider, err := New(Options{APIKey: "test", BaseURL: server.URL})
	require.NoError(t, err)
	defer provider.Close()

	_, err = provider.Create(context.Background(), llm.ResponseParams{
		Input:     []llm.Message{{Role: llm.User, Content: "hi"}},
		Reasoning: llm.ReasoningParams{Effort: "low"},
	})
	require.ErrorContains(t, err, "does not reason")
	select {
	case body := <-sent:
		t.Fatalf("a request reached the vendor: %v", body)
	default:
	}
}
