package mistral

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
)

func TestRequiresAPIKey(t *testing.T) {
	t.Setenv("MISTRAL_API_KEY", "")

	_, err := New(Options{})
	require.ErrorContains(t, err, "MISTRAL_API_KEY")
}

func TestUsesOverrideKeyAndBaseURL(t *testing.T) {
	t.Setenv("MISTRAL_API_KEY", "")

	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"bonjour\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()

	provider, err := New(Options{
		APIKey:  "eu-mistral-key",
		BaseURL: server.URL + "/v1",
		Model:   "mistral-large-latest",
	})
	require.NoError(t, err)
	defer provider.Close()

	stream, err := provider.Create(t.Context(), llm.ResponseParams{
		Input: []llm.Message{{Role: llm.User, Content: "hello"}},
	})
	require.NoError(t, err)
	response, err := llm.Collect(stream)
	require.NoError(t, err)
	require.Equal(t, "bonjour", response.OutputText)
	require.Equal(t, "Bearer eu-mistral-key", gotAuth)
}
