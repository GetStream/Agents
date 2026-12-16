//go:build integration

package api

import (
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/fakeprovider"
	"github.com/GetStream/Vision-Agents/acceleration/internal/errcode"
)

// A binding's allow_guest: what the configs endpoints accept (ConfigsSuite), and a guest
// session calling an opted-in fixed binding while non-opted-in bindings are still dropped
// (SessionConnectorsSuite).

func (s *ConfigsSuite) TestAllowGuestOnAFixedBindingIsStoredAndReadBack() {
	binding := fixedLinear("issues", s.connection(""))
	binding["allow_guest"] = true
	created := s.createConfig(map[string]any{"name": "public", "connectors": []map[string]any{binding}})

	s.True(value(s.read(created.Id).Connectors)[0].AllowGuest)

	patched := fixedLinear("issues", s.connection(""))
	patched["allow_guest"] = false
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPatch, "/v1/agents/configs/"+created.Id,
		map[string]any{"connectors": []map[string]any{patched}}, nil))
	s.False(value(s.read(created.Id).Connectors)[0].AllowGuest)
}

func (s *ConfigsSuite) TestABindingWithoutAllowGuestIsAnsweredWithoutAllowGuest() {
	created := s.createConfig(map[string]any{"name": "public", "connectors": []map[string]any{fixedLinear("issues", s.connection(""))}})

	status, raw := s.serverClient.call(http.MethodGet, "/v1/agents/configs/"+created.Id, nil)

	s.Require().Equal(http.StatusOK, status)
	s.NotContains(string(raw), "allow_guest")
}

func (s *ConfigsSuite) TestAllowGuestOnASessionBindingIsRefused() {
	binding := sessionSlack("inbox")
	binding["allow_guest"] = true

	status, failure := s.serverClient.failure(http.MethodPost, "/v1/agents/configs",
		map[string]any{"name": "public", "connectors": []map[string]any{binding}})

	s.Equal(http.StatusBadRequest, status)
	s.Contains(failure, `the connector binding "inbox" is not fixed and must not have allow_guest`)
}

func (s *ConfigsSuite) TestAllowGuestWithRequireApprovalIsRefused() {
	binding := fixedLinear("issues", s.connection(""))
	binding["allow_guest"] = true
	binding["require_approval"] = []string{"list_comments"}

	status, failure := s.serverClient.failure(http.MethodPost, "/v1/agents/configs",
		map[string]any{"name": "public", "connectors": []map[string]any{binding}})

	s.Equal(http.StatusBadRequest, status)
	s.Contains(failure, `the connector binding "issues" has allow_guest and require_approval: set only one of them`)
}

func (s *ConfigsSuite) TestAllowGuestWithSandboxIsRefused() {
	binding := fixedLinear("issues", s.connection(""))
	binding["allow_guest"] = true
	binding["sandbox"] = true

	status, failure := s.serverClient.failure(http.MethodPost, "/v1/agents/configs",
		map[string]any{"name": "public", "connectors": []map[string]any{binding}})

	s.Equal(http.StatusBadRequest, status)
	s.Contains(failure, `the connector binding "issues" has allow_guest and sandbox: set only one of them`)
}

// End-to-end: a guest session keeps and calls a fixed binding opted in with allow_guest, drops
// non-opted-in bindings beside it, and is still refused if it sends connector_bindings.
func (s *SessionConnectorsSuite) TestAGuestSessionCallsAFixedAllowGuestBindingAndDropsOthers() {
	connector := s.connector()
	appConn, echo := s.connection(nil, connector)
	allowed := s.binding("crm", connector, "fixed", appConn, echo)
	allowed["allow_guest"] = true
	other := s.binding("open", connector, "fixed", appConn, echo)
	config := s.config(allowed, other)
	before := s.provider.Hits(fakeprovider.PathMCP)

	opened := s.guestClient.createSession(CreateSessionRequest{ConfigId: &config})
	held := s.heldSession(opened.Id)
	s.Require().Len(held.Spec().ConnectorBindings, 1)
	s.Equal("crm", held.Spec().ConnectorBindings[0].Name)
	s.Contains(held.Tools(), connectorEcho)
	s.NotContains(held.Tools(), openEcho)

	ran := s.toolRanOn(s.serverClient.actingFor(s.guestClient), s.guestClient.opens("/v1/agents/sessions/"+opened.Id+"/events"), opened.Id)
	s.Equal(connectorEcho, ran["tool"])
	s.Equal(connectorEchoText, ran["result"])
	s.Empty(ran["error"])
	s.Greater(s.provider.Hits(fakeprovider.PathMCP), before)

	// Sending connector_bindings as a guest is still refused even when the config has an allow_guest binding.
	status, code, _ := s.refusedWith(s.guestClient, http.MethodPost, "/v1/agents/sessions",
		s.session(config, map[string]string{"crm": appConn}))
	s.Equal(http.StatusForbidden, status)
	s.Equal(errcode.PermissionDenied, code)
}
