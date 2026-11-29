//go:build integration

package api

import (
	"encoding/json"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// deviceSetupRefusal is what an end user's device is told when the agent config's connector
// bindings refuse its session.
const deviceSetupRefusal = "This agent's setup does not allow this session. " +
	"Your app's developer can see the reason by creating the session from the app's server."

// refusedAs is the status and the error body that client is answered request with.
func (s *SessionConnectorsSuite) refusedAs(client *testClient, method, path string, body any) (int, ErrorDetail) {
	status, payload := client.call(method, path, body)
	var answered ErrorResponse
	s.Require().NoError(json.Unmarshal(payload, &answered), string(payload))
	return status, answered.Error
}

// sensitiveConfig is a config of the internal app that binds nessy beside a github binding,
// stored past the config writes' check, as one stored before the rule held was.
func (s *SessionConnectorsSuite) sensitiveConfig() string {
	config := s.config(sessionNessy("customers"))
	stored, err := s.store.AgentConfigs.Get(s.T().Context(), s.customerID(), config)
	s.Require().NoError(err)
	stored.Connectors = append(stored.Connectors, store.ConnectorBinding{Name: "code", ConnectorID: "github",
		Connection: store.ConnectionBinding{Type: "session"}, Tools: []store.ToolGrant{{Name: "create_issue"}}})
	s.Require().NoError(s.store.AgentConfigs.Update(s.T().Context(), &stored))
	return config
}

// TestADeviceRefusedByTheConfigsConnectorBindingsIsNotToldWhichBindings: each rule that refuses
// a session for what its config binds gives a device the same fixed sentence, with the status
// and code the full text has, and gives the app's backend the full text as before.
func (s *SessionConnectorsSuite) TestADeviceRefusedByTheConfigsConnectorBindingsIsNotToldWhichBindings() {
	s.useApp(s.data.createAppAdmitting(store.AppSettings{InternalConnectors: new(true)}))
	connector := s.connector()
	mine, _ := s.connection(s.client, connector)
	appOwned, appsEcho := s.connection(nil, connector)
	fixed := s.config(s.binding("crm", connector, "fixed", appOwned, appsEcho))
	// A connector the caller has no connection to, so nothing is implied for its session binding.
	unconnected := s.connector()
	_, unconnectedEcho := s.connection(nil, unconnected)
	required := s.config(s.binding("crm", unconnected, "session", "", unconnectedEcho, true))
	sensitive := s.sensitiveConfig()
	cases := []struct {
		name    string
		request CreateSessionRequest
		full    string
	}{
		{"a config that binds a sensitive connector beside one that sends data out", s.session(sensitive, nil),
			`session: connector binding "customers" binds "nessy", whose tools read private data, ` +
				`and connector binding "code" can send data out with no person's approval: take them out of this ` +
				`config, or add to each binding's require_approval its tools that do not only read: "code" create_issue`},
		{"a required binding the session names no connection for", s.session(required, nil),
			`session: required connector "crm" cannot be used: no_selection: ` +
				`the session named no connection for it in connector_bindings`},
		{"a fixed binding given a connection of the caller's", s.session(fixed, map[string]string{"crm": mine}),
			`session: connector "crm" has the agent config's fixed connection, which a session cannot replace`},
		{"a connection for a binding the config does not have", s.session(fixed, map[string]string{"billing": mine}),
			`session: the agent config has no connector binding "billing" to choose a connection for`},
	}

	for _, refused := range cases {
		s.Run(refused.name, func() {
			serverStatus, server := s.refusedAs(s.serverClient.actingFor(s.client), http.MethodPost, "/v1/agents/sessions", refused.request)
			status, device := s.refusedAs(s.client, http.MethodPost, "/v1/agents/sessions", refused.request)

			s.Equal(http.StatusBadRequest, serverStatus)
			s.Equal(refused.full, server.Message)
			s.Equal(http.StatusBadRequest, status)
			s.Equal(deviceSetupRefusal, device.Message)
			s.Equal(server.Code, device.Code)
			s.Equal(server.Type, device.Type)
		})
	}
}

// TestACarriedOnChatTheConfigNowRefusesIsAnsweredAsANewSessionIs: a config that gained a
// required binding after a chat ended refuses the fork, the resume and the watch that carry the chat on,
// and each answers a device in the fixed sentence and the backend with the full text.
func (s *SessionConnectorsSuite) TestACarriedOnChatTheConfigNowRefusesIsAnsweredAsANewSessionIs() {
	connector := s.connector()
	_, echo := s.connection(nil, connector)
	config := s.config()
	opened := s.client.createSession(s.session(config, nil))
	s.storedSelections(opened.Id)
	s.client.stopSession(opened.Id)
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPatch, "/v1/agents/configs/"+config,
		map[string]any{"connectors": []map[string]any{s.binding("crm", connector, "session", "", echo, true)}}, nil))
	full := `session: required connector "crm" cannot be used: no_selection: ` +
		`the session named no connection for it in connector_bindings`
	routes := []struct {
		name, method, path string
		body               any
	}{
		{"a fork", http.MethodPost, "/v1/agents/sessions/" + opened.Id + "/fork", ForkSessionRequest{Messages: pointerTo(false)}},
		{"a resume", http.MethodPost, "/v1/agents/sessions/" + opened.Id + "/resume", ResumeSessionRequest{}},
		{"a watch", http.MethodGet, "/v1/agents/sessions/" + opened.Id + "/events", nil},
	}

	for _, route := range routes {
		s.Run(route.name, func() {
			_, device := s.refusedAs(s.client, route.method, route.path, route.body)
			serverStatus, server := s.refusedAs(s.serverClient.actingFor(s.client), route.method, route.path, route.body)

			s.Equal(deviceSetupRefusal, device.Message)
			s.Equal(http.StatusBadRequest, serverStatus)
			s.Equal(full, server.Message)
			s.Equal(server.Code, device.Code)
		})
	}
}

// TestASocketStartRefusedByTheConfigsConnectorBindingsIsAnsweredAsASessionIs: the start frame
// carries createSession's body, so its refusal frame says what createSession answers.
func (s *SessionConnectorsSuite) TestASocketStartRefusedByTheConfigsConnectorBindingsIsAnsweredAsASessionIs() {
	connector := s.connector()
	_, echo := s.connection(nil, connector)
	config := s.config(s.binding("crm", connector, "session", "", echo, true))
	start := map[string]any{"type": "start", "sample_rate": 24_000, "session": map[string]any{"config_id": config}}

	asDevice := s.client.opens("/v1/agents/socket")
	s.Require().NoError(asDevice.WriteJSON(start))
	device := s.await(asDevice, "error")
	asBackend := s.serverClient.actingFor(s.client).opens("/v1/agents/socket")
	s.Require().NoError(asBackend.WriteJSON(start))
	backend := s.await(asBackend, "error")

	s.Equal(deviceSetupRefusal, device["error"])
	s.Equal(`session: required connector "crm" cannot be used: no_selection: `+
		`the session named no connection for it in connector_bindings`, backend["error"])
	s.Equal(backend["code"], device["code"])
	s.Equal(backend["error_type"], device["error_type"])
}

// TestADeviceStillReadsTheRefusalOfItsOwnConnectorSelections: choosing one binding's connection
// twice is a mistake in what the device sent, not in the config, so the device is told as before.
func (s *SessionConnectorsSuite) TestADeviceStillReadsTheRefusalOfItsOwnConnectorSelections() {
	connector := s.connector()
	mine, echo := s.connection(s.client, connector)
	config := s.config(s.binding("crm", connector, "session", "", echo))
	twice := []SessionConnectorBinding{{Name: "crm", ConnectionId: mine}, {Name: "crm", ConnectionId: mine}}

	status, failure := s.client.failure(http.MethodPost, "/v1/agents/sessions",
		CreateSessionRequest{ConfigId: &config, ConnectorBindings: &twice})

	s.Equal(http.StatusBadRequest, status)
	s.Equal(`session: connector "crm" is chosen twice`, failure)
}
