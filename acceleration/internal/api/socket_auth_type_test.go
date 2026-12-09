//go:build integration

package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
)

// ByCustomerSocketSuite covers who a session's socket is on a router in proxy mode with
// nothing in front, where a socket naming no auth type is a backend: a browser's socket cannot
// set the header, so a device says so in the query instead.
type ByCustomerSocketSuite struct {
	RouterSuite
}

func TestByCustomerSocketSuite(t *testing.T) {
	byCustomer := new(ByCustomerSocketSuite)
	byCustomer.byCustomer = true
	runSuite(t, byCustomer)
}

func (s *ByCustomerSocketSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *ByCustomerSocketSuite) TestADeviceSocketWithAuthenticatedKindIsAskedToRunTheDevicesTool() {
	device := s.noAuthClient(auth.KindAuthenticated, s.utils.uuid())
	opened := device.createSession(s.askingForATool())
	socket := device.opens("/v1/agents/sessions/" + opened.Id + "/events")
	s.respondFor(device, opened.Id)

	s.Equal(true, s.await(socket, "tool_call")["run"])
}

func (s *ByCustomerSocketSuite) TestABackendSocketIsNotAskedToRunTheDevicesTool() {
	device := s.noAuthClient(auth.KindAuthenticated, s.utils.uuid())
	opened := device.createSession(s.askingForATool())
	backend := s.noAuthClient(auth.KindServer, device.userID)
	socket := backend.opens("/v1/agents/sessions/" + opened.Id + "/events")
	s.respondFor(device, opened.Id)

	s.NotEmpty(s.await(socket, "tool_ran")["error"], "the socket is a backend, which a device's own tool never runs on")
}

func (s *ByCustomerSocketSuite) TestABackendsSocketStillRunsTheBackendsTool() {
	backend := s.noAuthClient(auth.KindServer, s.utils.uuid())
	opened := backend.createSession(s.askingForATool())
	socket := backend.opens("/v1/agents/sessions/" + opened.Id + "/events")
	s.respondFor(backend, opened.Id)

	s.Equal(true, s.await(socket, "tool_call")["run"])
}

// noAuthClient is a caller presenting an unsigned JWT to a noauth router.
func (s *ByCustomerSocketSuite) noAuthClient(kind auth.Kind, userID string) *testClient {
	claims := map[string]any{
		"kind":            string(kind),
		"app_id":          s.customerID(),
		"organization_id": s.app.organization.ID,
		"user_id":         userID,
		"iat":             time.Now().Unix(),
		"exp":             time.Now().Add(time.Hour).Unix(),
	}
	token := unsignedJWT(s.T(), claims)
	header := http.Header{"Authorization": {"Bearer " + token}}
	k := user
	if kind == auth.KindServer {
		k = server
	}
	return &testClient{suite: &s.RouterSuite, header: header, apiKey: s.app.key, kind: k, userID: userID, token: token}
}

func unsignedJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	h, err := json.Marshal(map[string]any{"typ": "JWT"})
	require.NoError(t, err)
	p, err := json.Marshal(claims)
	require.NoError(t, err)
	return base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p) + "."
}

func (s *ByCustomerSocketSuite) askingForATool() CreateSessionRequest {
	return CreateSessionRequest{
		ConfigId:  pointerTo(s.orderConfig(s.noAuthClient(auth.KindServer, s.utils.uuid()))),
		Incognito: pointerTo(true),
		Tools: &[]SessionTool{{
			Name: lookupOrder, Description: "find an order by its number",
			Parameters: &map[string]any{"type": "object"},
		}},
	}
}

// respondFor has the app's backend ask for the next turn, which only a backend may.
func (s *ByCustomerSocketSuite) respondFor(user *testClient, id string) {
	s.Require().Equal(http.StatusNoContent, s.noAuthClient(auth.KindServer, user.userID).do(http.MethodPost,
		"/v1/agents/sessions/"+id+"/respond", SayRequest{Text: "where is my order"}, nil))
}
