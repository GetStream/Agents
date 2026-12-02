//go:build integration

package api

import (
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
)

// A request that is wrong in two ways is told of the same one as before. A caller who handles that answer would be
// told another one.
func (s *SessionCreateSuite) TestTheFirstThingWrongWithARequestIsTheOneItIsToldOf() {
	call := &SessionCall{Type: "default", Id: "call-" + s.utils.uuid()}
	floor := &FloorControl{MaxWaitMs: new(5)}
	missing := new(s.utils.uuid())
	for _, row := range []struct {
		name    string
		request CreateSessionRequest
		status  int
		message string
	}{
		{"call before config", CreateSessionRequest{Call: call, ConfigId: missing}, http.StatusBadRequest, apierr.ErrCallWithoutVoice.Message},
		{"call before floor control", CreateSessionRequest{Call: call, FloorControl: floor}, http.StatusBadRequest, apierr.ErrCallWithoutVoice.Message},
		{"config before floor control", CreateSessionRequest{ConfigId: missing, FloorControl: floor}, http.StatusNotFound, errUnknownConfig.Message},
	} {
		status, message := s.serverClient.failure(http.MethodPost, "/v1/agents/sessions", row.request)
		s.Equal(row.status, status, row.name)
		s.Equal(row.message, message, row.name)
	}
}
