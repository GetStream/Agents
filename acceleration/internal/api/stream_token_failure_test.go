package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

// The token the router holds for a customer's Stream app can sit under the app's data key. When KMS
// does not answer, every operation that acts in the app fails with it, and the cause names the KMS
// key.
var streamTokenFault = fmt.Errorf("streamapp: cannot open the token held for this app: %w: kms: projects/acme/cryptoKeys/k is down",
	streamapp.ErrTokenKeyUnavailable)

func TestAStreamTokenThatKMSCannotOpenIsAnswered503ByAnOperationWithoutSayingWhy(t *testing.T) {
	answer := answerFailure(humatest.NewContext(nil, httptest.NewRequest(http.MethodGet, "/", nil), httptest.NewRecorder()),
		http.StatusInternalServerError, "unexpected", streamTokenFault)

	require.Equal(t, errStreamTokenUnavailable, answer)
	require.Equal(t, http.StatusServiceUnavailable, answer.GetStatus())
	require.NotContains(t, answer.Error(), "kms")
}

func TestAStreamTokenThatKMSCannotOpenIsAnswered503ByARouteServedByHandWithoutSayingWhy(t *testing.T) {
	recorder := httptest.NewRecorder()

	writeFailure(recorder, httptest.NewRequest(http.MethodGet, "/", nil), streamTokenFault)

	var answered ErrorResponse
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &answered), recorder.Body.String())
	require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	require.Equal(t, errStreamTokenUnavailable.Code, answered.Error.Code)
	require.Equal(t, errStreamTokenUnavailable.Message, answered.Error.Message)
	require.NotContains(t, recorder.Body.String(), "kms")
}

// Catches a mapping that answers every failure as unavailable: one that is not the key's keeps the
// answer of a failure of the router's own.
func TestAnyOtherFailureOfAStreamAppStaysAnInternalError(t *testing.T) {
	other := errors.New("streamapp: cannot open the token held for this app, see the router log for the cause")

	answer := answerFailure(humatest.NewContext(nil, httptest.NewRequest(http.MethodGet, "/", nil), httptest.NewRecorder()),
		http.StatusInternalServerError, "unexpected", other)
	recorder := httptest.NewRecorder()
	writeFailure(recorder, httptest.NewRequest(http.MethodGet, "/", nil), other)

	require.Equal(t, internalError(), answer)
	require.Equal(t, http.StatusInternalServerError, recorder.Code)
}
