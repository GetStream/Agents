package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
)

// A management route mounted with no management auth wired answers as a deployment with no
// manage keys does, with the shared error and no setting named, and never reaches the handler.
func TestManagementWithNoAuthWiredAnswersTheSharedNotConfiguredError(t *testing.T) {
	reached := false
	handler := RequireManage{}.Handle(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil))

	require.False(t, reached)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	var answered apierr.ErrorResponse
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &answered))
	require.Equal(t, apierr.ErrNoManagement.Message, answered.Error.Message)
	require.Equal(t, "not_configured", answered.Error.Code)
	require.Equal(t, &apierr.ErrorContext{Feature: "management"}, answered.Error.Context)
	require.NotContains(t, recorder.Body.String(), "ROUTER_")
}
