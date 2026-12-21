//go:build integration

package llmrouter_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/refusal"
	"github.com/GetStream/Vision-Agents/acceleration/internal/errcode"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llmrouter"
)

// A request whose every model is out of room is answered as a direct request whose prompt costs
// the per-request cap is: a 402 system_limit_reached.
func TestARequestWhoseEveryModelIsOutOfRoomIsAnswered402SystemLimitReached(t *testing.T) {
	answer := refusal.RefusedRequest(llmrouter.RefusedForNoRoom(t))

	var api apierr.APIError
	require.ErrorAs(t, answer, &api)
	require.Equal(t, http.StatusPaymentRequired, api.Status())
	require.Equal(t, errcode.SystemLimitReached, api.Code)
	require.Equal(t, "the tier's per-request cost limit leaves no room for a response after the prompt", api.Message)
}
