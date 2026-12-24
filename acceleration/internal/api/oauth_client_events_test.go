//go:build integration

package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routes"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/providers"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/verifiers/ed25519header"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/verifiers/hmacheader"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/verifiers/standardwebhooks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// OAuthClientEventsSuite is the events URL of a record that has an events id:
// POST and GET /v1/connectors/events/{connector_id}/oauth-client/{events_id}. Nothing mints an
// events id yet, so each record is written through the store with one. What reaches a customer
// is read at the customer's event destinations, which take every event.
type OAuthClientEventsSuite struct {
	RouterSuite

	// legacy is a Slack app of the test's app without an events id, on the provider app URL.
	legacy store.ConnectorOAuthClient
}

func TestOAuthClientEventsSuite(t *testing.T) {
	runSuite(t, new(OAuthClientEventsSuite))
}

// SetupSuite registers the three verifiers the built-in channels use and an event forwarder. The
// suite has a database of its own, since its forwarder sends every forward queued in it.
func (s *OAuthClientEventsSuite) SetupSuite() {
	s.database = "oauth_client_events"
	hmac, webhooks, signature := hmacheader.New(), standardwebhooks.New(), ed25519header.New()
	s.connectors = core.Registry{Verifiers: map[string]core.Verifier{
		hmac.Name(): hmac, webhooks.Name(): webhooks, signature.Name(): signature,
	}}
	s.forwardHTTP = destinationClient()
	s.RouterSuite.SetupSuite()
	s.Require().NoError(s.store.ConnectorDefinitions.Seed(context.Background(), providers.FS))
}

func (s *OAuthClientEventsSuite) SetupTest() {
	s.useApp(s.data.createApp())
	s.legacy = seedSlackProviderApp(&s.RouterSuite, "slack_bot", "synthetic-signing-"+s.utils.uuid())
}

func (s *OAuthClientEventsSuite) TestTwoRecordsThatShareAProviderAppIDEachTakeOnlyTheirOwnEvents() {
	app := "A" + strings.ToUpper(rand.Text())
	mineSecret, theirsSecret := "synthetic-signing-"+s.utils.uuid(), "synthetic-signing-"+s.utils.uuid()
	mine := s.withEventsID("slack_bot", app, mineSecret)
	mineTarget := s.everyEvent("slack_bot")
	s.useApp(s.data.createApp())
	theirs := s.withEventsID("slack_bot", app, theirsSecret)
	theirsTarget := s.everyEvent("slack_bot")
	mineBody, theirsBody := s.slackReaction(app), s.slackReaction(app)

	mineStatus, _, _ := s.post(eventsPathOf(mine), s.signedWith(mineBody, time.Now(), mineSecret))
	theirsStatus, _, _ := s.post(eventsPathOf(theirs), s.signedWith(theirsBody, time.Now(), theirsSecret))

	s.Equal(http.StatusOK, mineStatus)
	s.Equal(http.StatusOK, theirsStatus)
	s.Equal(mineBody, s.forwardedTo(mineTarget, 1)[0].body)
	s.Equal(theirsBody, s.forwardedTo(theirsTarget, 1)[0].body)
	s.Never(func() bool { return len(mineTarget.requests()) > 1 || len(theirsTarget.requests()) > 1 }, dropped, 20*time.Millisecond)
}

func (s *OAuthClientEventsSuite) TestAnEventSignedWithAnotherRecordsSecretIsRefusedOnThisRecordsURL() {
	app := "A" + strings.ToUpper(rand.Text())
	mineSecret := "synthetic-signing-" + s.utils.uuid()
	s.withEventsID("slack_bot", app, mineSecret)
	mineTarget := s.everyEvent("slack_bot")
	s.useApp(s.data.createApp())
	theirs := s.withEventsID("slack_bot", app, "synthetic-signing-"+s.utils.uuid())
	theirsTarget := s.everyEvent("slack_bot")

	status, body, _ := s.post(eventsPathOf(theirs), s.signedWith(s.slackReaction(app), time.Now(), mineSecret))

	s.Equal(http.StatusUnauthorized, status)
	s.Equal(unverifiedRefusal.body, withoutDuration([]byte(body)))
	s.Never(func() bool { return len(mineTarget.requests())+len(theirsTarget.requests()) > 0 }, dropped, 20*time.Millisecond)
}

// https://docs.linqapp.com/guides/webhooks/index.md
func (s *OAuthClientEventsSuite) TestALinqEventOnARecordsOwnURLReachesOnlyItsCustomer() {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	secret := "whsec_" + base64.StdEncoding.EncodeToString(key)
	record := s.withEventsID("linq", "line-"+s.utils.uuid(), secret)
	mine := s.everyEvent("linq")
	s.useApp(s.data.createApp())
	theirs := s.everyEvent("linq")
	body := []byte(`{"event_type":"message.delivered","data":{"id":"` + s.utils.uuid() + `"}}`)

	status, _, _ := s.post(eventsPathOf(record), s.linqSigned(body, time.Now(), secret))

	s.Equal(http.StatusOK, status)
	s.Equal(body, s.forwardedTo(mine, 1)[0].body)
	s.Never(func() bool { return len(theirs.requests()) > 0 }, dropped, 20*time.Millisecond)
}

// https://developers.telnyx.com/docs/messaging/messages/receiving-webhooks
func (s *OAuthClientEventsSuite) TestATelnyxEventOnARecordsOwnURLReachesOnlyItsCustomer() {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	record := s.withEventsID("telnyx", "profile-"+s.utils.uuid(), base64.StdEncoding.EncodeToString(public))
	mine := s.everyEvent("telnyx")
	s.useApp(s.data.createApp())
	theirs := s.everyEvent("telnyx")
	body := []byte(`{"data":{"event_type":"message.finalized","id":"` + s.utils.uuid() + `","payload":{}}}`)

	status, _, _ := s.post(eventsPathOf(record), s.telnyxSigned(body, time.Now(), private))

	s.Equal(http.StatusOK, status)
	s.Equal(body, s.forwardedTo(mine, 1)[0].body)
	s.Never(func() bool { return len(theirs.requests()) > 0 }, dropped, 20*time.Millisecond)
}

func (s *OAuthClientEventsSuite) TestABadSignatureOnARecordsOwnURLIsRefusedAsUnsigned() {
	record := s.withEventsID("slack_bot", "A"+strings.ToUpper(rand.Text()), "synthetic-signing-"+s.utils.uuid())

	s.refusedAsUnsigned(eventsRouteOf(record))
}

// The slack_bot manifest refuses a signature older than five minutes (channel.verifier.max_age).
func (s *OAuthClientEventsSuite) TestAStaleSignatureOnARecordsOwnURLIsRefused() {
	secret := "synthetic-signing-" + s.utils.uuid()
	record := s.withEventsID("slack_bot", "A"+strings.ToUpper(rand.Text()), secret)
	target := s.everyEvent("slack_bot")

	status, body, _ := s.post(eventsPathOf(record), s.signedWith(s.slackReaction(record.ProviderAppID), time.Now().Add(-10*time.Minute), secret))

	s.Equal(http.StatusUnauthorized, status)
	s.Equal(unverifiedRefusal.body, withoutDuration([]byte(body)))
	s.Never(func() bool { return len(target.requests()) > 0 }, dropped, 20*time.Millisecond)
}

// Each shape is one an events id never has, so no query may run for it: a read of the table
// would fail and answer 500.
func (s *OAuthClientEventsSuite) TestAMalformedEventsIDIsRefusedAsUnsignedWithoutAQuery() {
	unsigned := s.unsignedAnswer()
	s.failQueries("events_id")
	id := rand.Text()
	for _, malformed := range []string{strings.ToLower(id), id[:25], id + "A", "1" + id[1:], "8" + id[1:]} {
		s.Equal(unsigned, s.unverified("slack_bot"+routes.OAuthClientEventsSegment+malformed), malformed)
	}
}

func (s *OAuthClientEventsSuite) TestAnEventsIDNoRecordHasIsRefusedAsUnsigned() {
	s.refusedAsUnsigned("slack_bot" + routes.OAuthClientEventsSegment + rand.Text())
}

func (s *OAuthClientEventsSuite) TestAnEventsIDOfAnotherConnectorIsRefusedAsUnsigned() {
	record := s.withEventsID("whatsapp", "1"+s.utils.uuid()[:8], "synthetic-signing-"+s.utils.uuid())

	s.refusedAsUnsigned("slack_bot" + routes.OAuthClientEventsSegment + record.EventsID)
}

func (s *OAuthClientEventsSuite) TestARecordWithoutASigningSecretIsRefusedAsUnsigned() {
	record := &store.ConnectorOAuthClient{
		CustomerID: s.customerID(), ConnectorID: "slack_bot", Registration: core.ClientCustomer,
		ClientID: "synthetic-client", ProviderAppID: "A" + strings.ToUpper(rand.Text()), EventsID: rand.Text(),
	}
	_, err := s.store.ConnectorOAuthClients.Upsert(context.Background(), record)
	s.Require().NoError(err)

	s.refusedAsUnsigned(eventsRouteOf(*record))
}

// github has no channel, so it reads no provider app's events.
func (s *OAuthClientEventsSuite) TestARecordOfAConnectorThatReadsNoProviderAppEventsIsRefusedAsUnsigned() {
	record := s.withEventsID("github", "synthetic-github-"+s.utils.uuid(), "synthetic-signing-"+s.utils.uuid())

	s.refusedAsUnsigned(eventsRouteOf(record))
}

func (s *OAuthClientEventsSuite) TestARecordWhoseCustomerHasNoDefinitionIsRefusedAsUnsigned() {
	connector := "no_such_definition_" + strings.ReplaceAll(s.utils.uuid(), "-", "")
	app, eventsID := "synthetic-gone-"+s.utils.uuid(), rand.Text()
	sealed, err := s.sealer.SealWithAAD("synthetic-signing", providerAppAAD(s.customerID(), connector, app))
	s.Require().NoError(err)
	// Put refuses a client whose connector has no definition, so the row is written as it was
	// before the definition went.
	_, err = s.store.GlobalDB().NewRaw(`INSERT INTO connector_oauth_clients (customer_id, connector_id, registration, client_id,
provider_app_id, events_id, signing_secret_sealed, signing_kek_version) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		s.customerID(), connector, core.ClientCustomer, "synthetic-client", app, eventsID, sealed, s.sealer.CurrentVersion()).Exec(context.Background())
	s.Require().NoError(err)

	s.refusedAsUnsigned(connector + routes.OAuthClientEventsSegment + eventsID)
}

func (s *OAuthClientEventsSuite) TestARecordThatCannotBeReadIsAFailure() {
	s.failQueries("events_id")

	status, _, _ := s.post(providerAppEventsPath+"slack_bot"+routes.OAuthClientEventsSegment+rand.Text(),
		s.signedWith([]byte(`{"type":"event_callback"}`), time.Now(), "synthetic-signing"))

	s.Equal(http.StatusInternalServerError, status)
}

// A secret that does not open is a fault of the router, not of the request, so the provider
// sends the event again.
func (s *OAuthClientEventsSuite) TestARecordWhoseSigningSecretDoesNotOpenIsAFailure() {
	record := &store.ConnectorOAuthClient{
		CustomerID: s.customerID(), ConnectorID: "slack_bot", Registration: core.ClientCustomer,
		ProviderAppID: "A" + strings.ToUpper(rand.Text()), EventsID: rand.Text(),
		SigningSecretSealed: []byte("sealed"), SigningKEKVersion: s.sealer.CurrentVersion(),
	}
	_, err := s.store.ConnectorOAuthClients.Upsert(context.Background(), record)
	s.Require().NoError(err)

	status, _, _ := s.post(eventsPathOf(*record), s.signedWith(s.slackReaction(record.ProviderAppID), time.Now(), ""))

	s.Equal(http.StatusInternalServerError, status)
}

func (s *OAuthClientEventsSuite) TestABodyOverTheCapIsRefusedOnARecordsOwnURL() {
	secret := "synthetic-signing-" + s.utils.uuid()
	record := s.withEventsID("slack_bot", "A"+strings.ToUpper(rand.Text()), secret)

	status, body, _ := s.post(eventsPathOf(record), s.signedWith(make([]byte, maxConnectorEventBytes+1), time.Now(), secret))

	s.Equal(http.StatusRequestEntityTooLarge, status)
	s.Contains(body, `"message":"the event must be 256 KiB or smaller"`)
}

// A record with an events id is found only by it, so the provider app URL of its app id has
// no record to verify with.
func (s *OAuthClientEventsSuite) TestARecordWithAnEventsIDIsNotServedOnTheProviderAppURL() {
	secret := "synthetic-signing-" + s.utils.uuid()
	record := s.withEventsID("slack_bot", "A"+strings.ToUpper(rand.Text()), secret)
	target := s.everyEvent("slack_bot")

	status, body, _ := s.post(providerAppEventsPath+"slack_bot/"+record.ProviderAppID,
		s.signedWith(s.slackReaction(record.ProviderAppID), time.Now(), secret))

	s.Equal(http.StatusUnauthorized, status)
	s.Equal(unverifiedRefusal.body, withoutDuration([]byte(body)))
	s.Never(func() bool { return len(target.requests()) > 0 }, dropped, 20*time.Millisecond)
}

func (s *OAuthClientEventsSuite) TestARecordWithoutAnEventsIDIsStillServedOnTheProviderAppURL() {
	secret := "synthetic-signing-" + s.utils.uuid()
	legacy := seedSlackProviderApp(&s.RouterSuite, "slack_bot", secret)
	target := s.everyEvent("slack_bot")
	body := s.slackReaction(legacy.ProviderAppID)

	status, _, _ := s.post(providerAppEventsPath+"slack_bot/"+legacy.ProviderAppID, s.signedWith(body, time.Now(), secret))

	s.Equal(http.StatusOK, status)
	s.Equal(body, s.forwardedTo(target, 1)[0].body)
}

// https://developers.facebook.com/docs/graph-api/webhooks/getting-started («Verification Requests»)
func (s *OAuthClientEventsSuite) TestAHandshakeOnARecordsOwnURLIsAnsweredWithTheProviderAppIDAsItsToken() {
	record := s.withEventsID("whatsapp", "1"+s.utils.uuid()[:8], "synthetic-signing-"+s.utils.uuid())

	status, body := s.handshake(eventsRouteOf(record), record.ProviderAppID)

	s.Equal(http.StatusOK, status)
	s.Equal("987", body)
}

func (s *OAuthClientEventsSuite) TestAHandshakeWithAnotherVerifyTokenIsNotAnswered() {
	record := s.withEventsID("whatsapp", "1"+s.utils.uuid()[:8], "synthetic-signing-"+s.utils.uuid())

	s.notAnswered(s.handshake(eventsRouteOf(record), record.ProviderAppID+"0"))
}

func (s *OAuthClientEventsSuite) TestAHandshakeOnAnEventsIDNoRecordHasIsNotAnswered() {
	s.notAnswered(s.handshake("whatsapp"+routes.OAuthClientEventsSegment+rand.Text(), "1234"))
}

func (s *OAuthClientEventsSuite) TestAHandshakeOnAMalformedEventsIDIsNotAnsweredWithoutAQuery() {
	s.failQueries("events_id")

	s.notAnswered(s.handshake("whatsapp"+routes.OAuthClientEventsSegment+strings.ToLower(rand.Text()), "1234"))
}

func (s *OAuthClientEventsSuite) TestAHandshakeOnTheProviderAppURLOfARecordWithAnEventsIDIsNotAnswered() {
	record := s.withEventsID("whatsapp", "1"+s.utils.uuid()[:8], "synthetic-signing-"+s.utils.uuid())

	s.notAnswered(s.handshake("whatsapp/"+record.ProviderAppID, record.ProviderAppID))
}

// withEventsID writes a record of the test's app for connector with its own events id, as a
// create will once the router mints one, with signingSecret sealed for it.
func (s *OAuthClientEventsSuite) withEventsID(connector, providerAppID, signingSecret string) store.ConnectorOAuthClient {
	record := &store.ConnectorOAuthClient{
		CustomerID: s.customerID(), ConnectorID: connector, Registration: core.ClientCustomer,
		ProviderAppID: providerAppID, EventsID: rand.Text(),
	}
	var err error
	record.SigningSecretSealed, err = s.sealer.SealWithAAD(signingSecret, providerAppAAD(record.CustomerID, connector, providerAppID))
	s.Require().NoError(err)
	record.SigningKEKVersion = s.sealer.CurrentVersion()
	_, err = s.store.ConnectorOAuthClients.Upsert(context.Background(), record)
	s.Require().NoError(err)
	return *record
}

// everyEvent is a destination of the test's app for connector that takes every event.
func (s *OAuthClientEventsSuite) everyEvent(connector string) *destination {
	target := newDestination(s.T())
	s.createDestination(connector, target.URL, store.ForwardAll)
	return target
}

// refusedAsUnsigned checks that an unsigned event on route, under the provider app path, gets
// the same answer as an unsigned event on the test app's Slack app without an events id.
func (s *OAuthClientEventsSuite) refusedAsUnsigned(route string) {
	s.T().Helper()
	s.Equal(s.unsignedAnswer(), s.unverified(route), route)
}

// unsignedAnswer is the answer to an unsigned event on the test app's Slack app without an
// events id.
func (s *OAuthClientEventsSuite) unsignedAnswer() providerAppRefusal {
	s.T().Helper()
	registered := s.unverified("slack_bot/" + s.legacy.ProviderAppID)
	pinned := registered
	pinned.headers = nil
	s.Equal(unverifiedRefusal, pinned)
	return registered
}

// handshake asks route, under the provider app path, for Meta's verification with token as
// the verify token.
func (s *OAuthClientEventsSuite) handshake(route, token string) (int, string) {
	query := url.Values{"hub.mode": {"subscribe"}, "hub.verify_token": {token}, "hub.challenge": {"987"}}
	request, err := http.NewRequest(http.MethodGet, s.server.URL+providerAppEventsPath+route+"?"+query.Encode(), nil)
	s.Require().NoError(err)
	response, err := http.DefaultClient.Do(request)
	s.Require().NoError(err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	s.Require().NoError(err)
	return response.StatusCode, string(body)
}

// notAnswered checks a handshake got the 405 of a method the route does not serve.
func (s *OAuthClientEventsSuite) notAnswered(status int, body string) {
	s.T().Helper()
	s.Equal(http.StatusMethodNotAllowed, status)
	s.Equal(`{"error":{"message":"the method \"GET\" is not allowed on this route","type":"method_not_allowed","code":"method_not_allowed","doc_url":"https://getstream.io/agents/docs/api/errors/#method_not_allowed"}}`,
		withoutDuration([]byte(body)))
}

// slackReaction is a reaction_added event of app (https://docs.slack.dev/reference/events/reaction_added),
// which the router reads nothing from.
func (s *OAuthClientEventsSuite) slackReaction(app string) []byte {
	return []byte(`{"token":"synthetic","team_id":"T0000TEAM","api_app_id":"` + app + `","event":{"type":"reaction_added",` +
		`"user":"U0000ALICE","reaction":"thumbsup","item":{"type":"message","channel":"C0000CHAN","ts":"1759740000.000100"}},` +
		`"type":"event_callback","event_id":"Ev` + strings.ReplaceAll(s.utils.uuid(), "-", "") + `"}`)
}

// eventsRouteOf is the record's own events URL under the provider app path.
func eventsRouteOf(record store.ConnectorOAuthClient) string {
	return record.ConnectorID + routes.OAuthClientEventsSegment + record.EventsID
}

// eventsPathOf is the path of the record's own events URL.
func eventsPathOf(record store.ConnectorOAuthClient) string {
	return providerAppEventsPath + eventsRouteOf(record)
}
