//go:build integration

package api

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// Stream staff set Stream's own Slack app as two customers' provider app. Each record gets its own
// events URL, which the customer's GET returns, and an event sent to one URL reaches only that
// customer. Defects caught: a record saved without an events id, which the second customer's PUT
// would then collide with, and an event that reaches the other customer.
func (s *OAuthClientEventsSuite) TestStreamsAppSetForTwoCustomersGivesEachItsOwnEventsURL() {
	s.servePublicURL()
	stream := s.useOperatorApp()
	staff := s.staffClient()
	// The app SetupTest made already has a Slack app, so the test starts with apps that have none.
	s.useApp(s.data.createApp())
	s.Require().Equal(http.StatusCreated, staff.do(http.MethodPut, operatorAppPath(s.customerID()), nil, nil))
	mine := s.storedOAuthClient("slack_bot")
	mineEvents := s.eventsIDOf("slack_bot")
	mineTarget := s.everyEvent("slack_bot")
	s.useApp(s.data.createApp())
	s.Require().Equal(http.StatusCreated, staff.do(http.MethodPut, operatorAppPath(s.customerID()), nil, nil))
	theirs := s.storedOAuthClient("slack_bot")
	theirsTarget := s.everyEvent("slack_bot")
	body := s.slackReaction(stream.AppID)

	status, _, _ := s.post(strings.TrimPrefix(mine.EventsURL, s.server.URL), s.signedWith(body, time.Now(), stream.SigningSecret))

	s.Equal(http.StatusOK, status)
	s.Equal(s.eventsURL("slack_bot", mineEvents), mine.EventsURL)
	s.Equal(s.eventsURL("slack_bot", s.eventsIDOf("slack_bot")), theirs.EventsURL)
	s.NotEqual(mine.EventsURL, theirs.EventsURL)
	s.Equal(body, s.forwardedTo(mineTarget, 1)[0].body)
	s.Never(func() bool { return len(theirsTarget.requests()) > 0 }, dropped, 20*time.Millisecond)
	status, _, _ = s.post(eventsPath("slack_bot", stream.AppID), s.signedWith(s.slackReaction(stream.AppID), time.Now(), stream.SigningSecret))
	s.Equal(http.StatusUnauthorized, status, "the URL that ends with Stream's app id serves neither record")
}

// A record of Stream's app saved before events ids keeps the URL that ends with the app id when
// staff set it again, so the URL Stream's app already sends to keeps working. Defect caught: a
// PUT that moves such a record to a new URL.
func (s *OAuthClientEventsSuite) TestStreamsAppSetAgainForARecordSavedBeforeEventsIDsKeepsItsURL() {
	s.servePublicURL()
	stream := s.useOperatorApp()
	staff := s.staffClient()
	s.useApp(s.data.createApp())
	s.Require().Equal(http.StatusCreated, staff.do(http.MethodPut, operatorAppPath(s.customerID()), nil, nil))
	_, err := s.store.GlobalDB().ExecContext(context.Background(),
		"UPDATE connector_oauth_clients SET events_id = NULL WHERE customer_id = ? AND connector_id = 'slack_bot'", s.customerID())
	s.Require().NoError(err)
	target := s.everyEvent("slack_bot")
	body := s.slackReaction(stream.AppID)

	s.Require().Equal(http.StatusOK, staff.do(http.MethodPut, operatorAppPath(s.customerID()), nil, nil))

	record, err := s.store.ConnectorOAuthClients.Get(context.Background(), s.customerID(), "slack_bot")
	s.Require().NoError(err)
	s.Empty(record.EventsID)
	s.Equal(s.eventsURL("slack_bot", stream.AppID), s.storedOAuthClient("slack_bot").EventsURL)
	status, _, _ := s.post(eventsPath("slack_bot", stream.AppID), s.signedWith(body, time.Now(), stream.SigningSecret))
	s.Equal(http.StatusOK, status)
	s.Equal(body, s.forwardedTo(target, 1)[0].body)
}

// useOperatorApp gives the router Stream's own Slack app for slack_bot for one test, as the
// SLACK_BOT_MCP_* variables of its environment.
func (s *OAuthClientEventsSuite) useOperatorApp() OperatorProviderApp {
	app := OperatorProviderApp{AppID: slackAppID(), ClientID: "operator-client-" + s.utils.uuid(),
		ClientSecret: "operator-secret-" + s.utils.uuid(), SigningSecret: s.secret()}
	environment := map[string]string{
		"SLACK_BOT_MCP_APP_ID": app.AppID, "SLACK_BOT_MCP_CLIENT_ID": app.ClientID,
		"SLACK_BOT_MCP_CLIENT_SECRET": app.ClientSecret, "SLACK_BOT_MCP_SIGNING_SECRET": app.SigningSecret,
	}
	was := s.router.operatorApps
	s.T().Cleanup(func() { s.router.operatorApps = was })
	s.router.operatorApps = ConnectorOperatorApps(func(name string) string { return environment[name] })
	return app
}

// storedOAuthClient is what GET .../oauth-client answers the test's app for connector.
func (s *OAuthClientEventsSuite) storedOAuthClient(connector string) StoredConnectorOAuthClient {
	var stored StoredConnectorOAuthClient
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, oauthClientPath(connector), nil, &stored))
	return stored
}
