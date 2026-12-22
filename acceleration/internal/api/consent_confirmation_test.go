//go:build integration

package api

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/fakeprovider"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// With require_consent_confirmation in the app policy, a consent that a session begins with a
// native app or loopback return_url keeps its grant until the session's own client confirms it.

// loopbackReturnURL is a CLI's local page, which the tests list without a port.
const loopbackReturnURL = "http://127.0.0.1:8080/done?from=cli"

// refusedConfirmation is the error frame of a confirm_consent that confirms nothing.
var refusedConfirmation = map[string]any{
	"type": "error", "context": "consent", "code": "invalid_request", "error_type": "invalid_request",
	"error":   "no consent waits for this confirmation: check authorization_id and confirmation_code",
	"doc_url": "https://getstream.io/agents/docs/api/errors/#invalid_request",
}

func (s *ChatLoginsSuite) TestAChatLoginReturningToANativeAppIsSavedOnlyOnceTheSessionConfirmsIt() {
	s.confirmingConsents(true)
	connector, grant := s.connector()
	opened := s.client.createSession(s.returningTo(s.session(s.config(connector, grant), nil), nativeReturnURL))
	events := s.client.opens("/v1/agents/sessions/" + opened.Id + "/events")
	s.ask(opened.Id)
	asked := s.loginOn(events, "")
	id, connection := asked["authorization_id"].(string), asked["connection_id"].(string)

	back := s.finishedElsewhere(asked)

	s.Equal("io.getstream.assistant", back.Scheme)
	code := back.Query().Get("confirmation_code")
	s.Regexp(handoffToken, code)
	s.Equal(url.Values{"from": {"composer"}, "connection_id": {connection}, "status": {consentAwaitingConfirmation},
		"authorization_id": {id}, "confirmation_code": {code}}, back.Query())
	s.Equal(ConnectionStatus(store.ConnectionPending), s.connectionOf(s.client, connection).Status, "nothing is saved yet")

	s.Equal(refusedConfirmation, s.confirm(events, id, "not-"+code))
	s.Equal(ConnectionStatus(store.ConnectionPending), s.connectionOf(s.client, connection).Status)

	confirmed, after := s.confirmedAndCarriedOn(events, id, code)
	s.Equal(map[string]any{"type": "consent_confirmed", "authorization_id": id, "connection_id": connection,
		"status": consentConnected}, confirmed)
	s.Equal(ConnectionStatus(store.ConnectionConnected), s.connectionOf(s.client, connection).Status)
	s.Equal(connectorEchoText, after.ran["result"], "the chat carries on as after any login")
	s.Equal([]string{"connected"}, after.statuses, "the button says the login is done")
	connectedAt := s.connectedAt(connection)

	s.Equal(refusedConfirmation, s.confirm(events, id, code), "a consent is confirmed once")
	s.Equal(connectedAt, s.connectedAt(connection), "the grant is stored once")
}

func (s *ChatLoginsSuite) TestAStepUpReturningToALoopbackPageIsSavedOnlyOnceTheSessionConfirmsIt() {
	s.confirmingConsents(true)
	mine, events, opened := s.steppingUpReturningTo(pointerTo(loopbackReturnURL))
	before := s.connectionOf(s.client, mine)
	s.ask(opened)
	asked := s.stepUpOn(events)
	id := asked["authorization_id"].(string)

	back := s.finishedElsewhere(asked)

	s.Equal("127.0.0.1:8080", back.Host)
	s.Equal(consentAwaitingConfirmation, back.Query().Get("status"))
	s.Equal(id, back.Query().Get("authorization_id"))
	s.Equal(before.GrantedScopes, s.connectionOf(s.client, mine).GrantedScopes, "the old grant stays until the confirmation")

	s.Equal(map[string]any{"type": "consent_confirmed", "authorization_id": id, "connection_id": mine, "status": consentConnected},
		s.confirm(events, id, back.Query().Get("confirmation_code")))
	s.NotEqual(before.GrantedScopes, s.connectionOf(s.client, mine).GrantedScopes, "the step-up's grant is stored")
}

// TestOnlyTheUserOfTheSessionCanConfirmItsConsent: another user sends the right code on a session
// of their own and is refused.
func (s *ChatLoginsSuite) TestOnlyTheUserOfTheSessionCanConfirmItsConsent() {
	s.confirmingConsents(true)
	connector, grant := s.connector()
	config := s.config(connector, grant)
	opened := s.client.createSession(s.returningTo(s.session(config, nil), nativeReturnURL))
	events := s.client.opens("/v1/agents/sessions/" + opened.Id + "/events")
	s.ask(opened.Id)
	asked := s.loginOn(events, "")
	id, connection := asked["authorization_id"].(string), asked["connection_id"].(string)
	code := s.finishedElsewhere(asked).Query().Get("confirmation_code")
	bob := s.data.createUser()
	bobs := bob.createSession(s.session(config, nil))

	s.Equal(refusedConfirmation, s.confirm(bob.opens("/v1/agents/sessions/"+bobs.Id+"/events"), id, code))
	s.Equal(ConnectionStatus(store.ConnectionPending), s.connectionOf(s.client, connection).Status)

	s.Equal(consentConnected, s.confirm(events, id, code)["status"], "the user of the session still can")
}

func (s *ChatLoginsSuite) TestAConfirmationAfterTheConsentExpiredIsRefused() {
	s.confirmingConsents(true)
	connector, grant := s.connector()
	opened := s.client.createSession(s.returningTo(s.session(s.config(connector, grant), nil), nativeReturnURL))
	events := s.client.opens("/v1/agents/sessions/" + opened.Id + "/events")
	s.ask(opened.Id)
	asked := s.loginOn(events, "")
	id := asked["authorization_id"].(string)
	code := s.finishedElsewhere(asked).Query().Get("confirmation_code")
	_, err := s.store.GlobalDB().ExecContext(context.Background(),
		"UPDATE connector_authorization_attempts SET expires_at = now() - interval '1 second' WHERE id = ?", id)
	s.Require().NoError(err)

	s.Equal(refusedConfirmation, s.confirm(events, id, code))
	s.Equal(ConnectionStatus(store.ConnectionPending), s.connectionOf(s.client, asked["connection_id"].(string)).Status)
}

// The controls below expect what the existing tests of the same consents expect, now with the setting on.

func (s *ChatLoginsSuite) TestWithConfirmationOnAChatLoginReturningToAnHTTPSPageConnectsAtTheCallback() {
	s.confirmingConsents(true)
	connector, grant := s.connector()
	opened := s.client.createSession(s.returningTo(s.session(s.config(connector, grant), nil), appReturnURL))
	events := s.client.opens("/v1/agents/sessions/" + opened.Id + "/events")

	s.ask(opened.Id)
	asked := s.loginOn(events, "")
	page, location, _ := s.loggedIn(asked)

	s.Equal(launchPageFrom(appOrigin), page)
	s.Equal(s.backAtTheApp(asked["connection_id"].(string)), location)
	s.Equal(connectorEchoText, s.carryOn(events).ran["result"])
}

func (s *ChatLoginsSuite) TestWithConfirmationOnAChatLoginWithoutAReturnURLEndsExactlyAsOnBase() {
	s.confirmingConsents(true)
	connector, grant := s.connector()
	opened := s.client.createSession(s.session(s.config(connector, grant), nil))
	events := s.client.opens("/v1/agents/sessions/" + opened.Id + "/events")

	s.ask(opened.Id)
	asked := s.loginOn(events, "")
	page, location, body := s.loggedIn(asked)

	s.assertEndsAsOnBase(asked["connection_id"].(string), page, location, body)
}

// TestWithConfirmationOnABackendsConsentReturningToANativeAppConnectsAtTheCallback: a consent
// that the backend begins (createAuthorization) has no session to confirm it.
func (s *ChatLoginsSuite) TestWithConfirmationOnABackendsConsentReturningToANativeAppConnectsAtTheCallback() {
	s.confirmingConsents(true)
	connector, _ := s.connector()
	as := s.serverClient.actingFor(s.client)
	var created Connection
	s.Require().Equal(http.StatusCreated, as.do(http.MethodPost, "/v1/agents/connections", userOwned(connector, s.client), &created))
	var started Authorization
	s.Require().Equal(http.StatusCreated, as.do(http.MethodPost, "/v1/agents/connections/"+created.ID+"/authorizations",
		AuthorizationRequest{ReturnURL: nativeReturnURL}, &started))

	b := newBrowser(&s.RouterSuite, s.provider)
	back, err := url.Parse(b.finish(s.consent(b.handOff(started))).Header.Get("Location"))
	s.Require().NoError(err)

	s.Equal(url.Values{"from": {"composer"}, "connection_id": {created.ID}, "status": {consentConnected}}, back.Query())
	s.Equal(ConnectionStatus(store.ConnectionConnected), s.connectionOf(s.client, created.ID).Status)
}

func (s *ChatLoginsSuite) TestWithConfirmationOnALoginDeniedAtTheProviderEndsAsOnBase() {
	s.confirmingConsents(true)
	connector, grant := s.connector()
	opened := s.client.createSession(s.returningTo(s.session(s.config(connector, grant), nil), nativeReturnURL))
	events := s.client.opens("/v1/agents/sessions/" + opened.Id + "/events")
	s.ask(opened.Id)
	asked := s.loginOn(events, "")
	s.provider.Use(fakeprovider.ClientCredentials, fakeprovider.ConsentDenied)

	back := s.finishedElsewhere(asked)

	s.Equal(url.Values{"from": {"composer"}, "connection_id": {asked["connection_id"].(string)}, "status": {consentDenied}},
		back.Query())
	s.Equal(conversation.AuthorizationDeclined, s.loginEndedOn(events), "the waiting call is told the person declined")
}

// confirmingConsents gives the test an app of its own whose policy lists the return URLs the
// tests send, and sets require_consent_confirmation to confirm.
func (s *ChatLoginsSuite) confirmingConsents(confirm bool) {
	s.useApp(s.data.createApp())
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/policies/app", map[string]any{
		"allowed_return_urls": []string{"https://app.example/connectors/done", "io.getstream.assistant:/gmail",
			"http://127.0.0.1/done"},
		"require_consent_confirmation": confirm,
	}, nil))
}

// finishedElsewhere is the consent asked finished in a browser that opened its launch_url with
// the token in the fragment, and where the callback sent that browser.
func (s *ChatLoginsSuite) finishedElsewhere(asked map[string]any) *url.URL {
	b := newBrowser(&s.RouterSuite, s.provider)
	b.get(asked["launch_url"].(string) + "#handoff_token=" + asked["handoff_token"].(string)).Body.Close()
	back, err := url.Parse(b.finish(s.consent(b.handOff(s.started(asked)))).Header.Get("Location"))
	s.Require().NoError(err)
	return back
}

// confirm sends confirm_consent on events, and returns its answer: consent_confirmed, or the
// error frame of the consent.
func (s *ChatLoginsSuite) confirm(events *websocket.Conn, id, code string) map[string]any {
	s.Require().NoError(events.WriteJSON(map[string]any{"type": "confirm_consent", "authorization_id": id, "confirmation_code": code}))
	s.Require().NoError(events.SetReadDeadline(time.Now().Add(settleFor)))
	for {
		var frame map[string]any
		s.Require().NoError(events.ReadJSON(&frame))
		if frame["type"] == "consent_confirmed" || frame["type"] == "error" && frame["context"] == "consent" {
			return frame
		}
	}
}

// confirmedAndCarriedOn is confirm with the right code, and what the chat showed until the call
// that waited for the login ran, which may be before or after consent_confirmed.
func (s *ChatLoginsSuite) confirmedAndCarriedOn(events *websocket.Conn, id, code string) (map[string]any, carriedOn) {
	s.Require().NoError(events.WriteJSON(map[string]any{"type": "confirm_consent", "authorization_id": id, "confirmation_code": code}))
	s.Require().NoError(events.SetReadDeadline(time.Now().Add(settleFor)))
	var confirmed map[string]any
	var seen carriedOn
	for confirmed == nil || seen.ran == nil {
		var frame map[string]any
		s.Require().NoError(events.ReadJSON(&frame))
		switch {
		case frame["type"] == "consent_confirmed" || frame["type"] == "error" && frame["context"] == "consent":
			confirmed = frame
		case frame["type"] == "tool_ran" && frame["tool"] == loginCallTool:
			seen.ran = frame
		case frame["type"] == "conversation_updated" && loginIn(frame, "connected") != nil && len(seen.statuses) == 0:
			seen.statuses = append(seen.statuses, "connected")
		}
	}
	return confirmed, seen
}

// loginEndedOn is the authorization status of the step of loginCallTool once its login ended.
func (s *ChatLoginsSuite) loginEndedOn(events *websocket.Conn) string {
	s.Require().NoError(events.SetReadDeadline(time.Now().Add(settleFor)))
	for {
		var frame map[string]any
		s.Require().NoError(events.ReadJSON(&frame))
		message, _ := frame["message"].(map[string]any)
		parts, _ := message["parts"].([]any)
		for _, part := range parts {
			step, _ := part.(map[string]any)
			authorization, _ := step["authorization"].(map[string]any)
			if step["name"] == loginCallTool && step["status"] == "cancelled" {
				return authorization["status"].(string)
			}
		}
	}
}

// connectedAt is when the connection's grant was stored.
func (s *ChatLoginsSuite) connectedAt(id string) time.Time {
	connection, err := s.store.ConnectorConnections.Get(context.Background(), s.customerID(), id)
	s.Require().NoError(err)
	s.Require().NotNil(connection.ConnectedAt)
	return *connection.ConnectedAt
}
