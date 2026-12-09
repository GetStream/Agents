package usage_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

func TestARejectionOfAnEventTheBatchDoesNotHoldIsAnError(t *testing.T) {
	answering := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"accepted":0,"duplicates":0,"rejected":[{"index":5,"reason":"missing_meter","message":"x"}],"mirrored":true}`))
	}))
	t.Cleanup(answering.Close)
	client, err := usage.NewClient(usage.ClientOptions{URL: answering.URL, Token: "token"})
	require.NoError(t, err)

	event := usage.Event{
		UsageID:          uuid.Must(uuid.NewV7()),
		OccurredAt:       time.Now().UTC().Truncate(time.Microsecond),
		OrganizationID:   "o1",
		OrganizationTier: usage.DefaultTier,
		AppID:            "app",
		APIKey:           "key",
		Meter:            "llm",
		Provider:         "openai",
		Model:            "gpt-test",
		Quantities:       map[string]int64{"input_tokens": 100, "output_tokens": 20},
		CostMicros:       1000,
		BaseCostMicros:   800,
		Billable:         true,
		Success:          true,
		Source:           "router/test/pod",
	}
	_, err = client.Ship(context.Background(), []usage.Event{event})

	require.ErrorContains(t, err, "refused event 5 of a batch of 1")
}
