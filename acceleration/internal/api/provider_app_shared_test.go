//go:build integration

package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/providers"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/verifiers/ed25519header"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/verifiers/hmacheader"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// SharedProviderAppSuite is the provider app events route when several apps saved the same
// provider app id, as they can once the unique index on (connector_id, provider_app_id) is
// gone: the suite drops it in its database of its own. Each app puts the provider app through
// the oauth-client PUT with its own secret and has a destination of its unhandled events. The
// router has no channel bridge, so a delivery that verifies reaches the destination of the app
// whose secret verified it, and no other.
type SharedProviderAppSuite struct {
	RouterSuite

	// app is the provider app id the test's apps share.
	app string
	// logged is what the router logged, at debug and up.
	logged *lockedLog
}

func TestSharedProviderAppSuite(t *testing.T) {
	runSuite(t, new(SharedProviderAppSuite))
}

// SetupSuite registers the verifiers of whatsapp (hmac_header) and telnyx (ed25519).
func (s *SharedProviderAppSuite) SetupSuite() {
	s.database = "shared_provider_app"
	signed, keyed := hmacheader.New(), ed25519header.New()
	s.connectors = core.Registry{Verifiers: map[string]core.Verifier{signed.Name(): signed, keyed.Name(): keyed}}
	s.forwardHTTP = destinationClient()
	s.logged = &lockedLog{}
	s.logs = s.logged
	s.RouterSuite.SetupSuite()
	s.Require().NoError(s.store.ConnectorDefinitions.Seed(context.Background(), providers.FS))
	_, err := s.store.GlobalDB().ExecContext(context.Background(), "DROP INDEX connector_oauth_clients_provider_app")
	s.Require().NoError(err)
}

func (s *SharedProviderAppSuite) SetupTest() {
	s.app = s.digits()
}

// sharer is one of the test's apps that saved the provider app, with the destination of its
// unhandled events.
type sharer struct {
	customerID string
	unhandled  *destination
}

// share has a new app put the test's provider app at connector with secret, and gives it a
// destination of its unhandled events.
func (s *SharedProviderAppSuite) share(connector, secret string) sharer {
	s.put(connector, secret)
	unhandled := newDestination(s.T())
	s.createDestination(connector, unhandled.URL, store.ForwardUnhandled)
	return sharer{customerID: s.customerID(), unhandled: unhandled}
}

// put has a new app put the test's provider app at connector with secret.
func (s *SharedProviderAppSuite) put(connector, secret string) {
	s.useApp(s.data.createApp())
	s.Require().Equal(http.StatusCreated, s.serverClient.do(http.MethodPut, oauthClientPath(connector),
		ConnectorOAuthClientRequest{ProviderAppID: s.app, SigningSecret: secret}, nil))
}

// whatsapp is a WhatsApp delivery of one text message.
func (s *SharedProviderAppSuite) whatsapp() []byte {
	body, err := json.Marshal(map[string]any{
		"object": "whatsapp_business_account",
		"entry": []map[string]any{{"id": "102290129340398", "changes": []map[string]any{{"field": "messages", "value": map[string]any{
			"messaging_product": "whatsapp",
			"metadata":          map[string]any{"display_phone_number": "15550783881", "phone_number_id": s.digits()},
			"messages": []map[string]any{{"from": "16505551234", "id": "wamid." + s.utils.uuid(), "timestamp": "1759740000",
				"type": "text", "text": map[string]any{"body": "Is it open on Sunday?"}}},
		}}}}},
	})
	s.Require().NoError(err)
	return body
}

// telnyx is a Telnyx message.received event.
func (s *SharedProviderAppSuite) telnyx() []byte {
	body, err := json.Marshal(map[string]any{"data": map[string]any{
		"event_type": "message.received", "id": s.utils.uuid(), "record_type": "event",
		"occurred_at": time.Now().UTC().Format(time.RFC3339Nano),
		"payload": map[string]any{"id": s.utils.uuid(), "direction": "inbound", "text": "Is it open on Sunday?",
			"from": map[string]any{"phone_number": "+16505551234"}, "to": []map[string]any{{"phone_number": "+17735550002"}}},
	}})
	s.Require().NoError(err)
	return body
}

// deliverWhatsApp posts body to the provider app's events URL signed as Meta signs it, with the
// hex HMAC-SHA256 of the body under secret in X-Hub-Signature-256.
func (s *SharedProviderAppSuite) deliverWhatsApp(body []byte, secret string) (int, ErrorDetail) {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return s.post("whatsapp", body, http.Header{"X-Hub-Signature-256": {"sha256=" + hex.EncodeToString(mac.Sum(nil))}})
}

// deliverTelnyx posts body to the provider app's events URL signed as Telnyx signs it, with the
// Ed25519 signature of {timestamp}|{body} under key.
func (s *SharedProviderAppSuite) deliverTelnyx(body []byte, key ed25519.PrivateKey) (int, ErrorDetail) {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature := ed25519.Sign(key, append([]byte(timestamp+"|"), body...))
	return s.post("telnyx", body, http.Header{
		"Telnyx-Signature-Ed25519": {base64.StdEncoding.EncodeToString(signature)},
		"Telnyx-Timestamp":         {timestamp},
	})
}

// post sends body with header to the test's provider app's events URL at connector, and
// returns the status and, for a failure, its error.
func (s *SharedProviderAppSuite) post(connector string, body []byte, header http.Header) (int, ErrorDetail) {
	request, err := http.NewRequest(http.MethodPost, s.server.URL+providerAppEventsPath+connector+"/"+s.app, bytes.NewReader(body))
	s.Require().NoError(err)
	request.Header = header
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	s.Require().NoError(err)
	defer response.Body.Close()
	answer, err := io.ReadAll(response.Body)
	s.Require().NoError(err)
	var failure ErrorResponse
	if response.StatusCode >= 300 {
		s.Require().NoError(json.Unmarshal(answer, &failure), "the error envelope: %s", answer)
	}
	return response.StatusCode, failure.Error
}

// handshake is Meta's Verify Token check on the test's provider app at whatsapp.
func (s *SharedProviderAppSuite) handshake() (int, string) {
	query := url.Values{"hub.mode": {"subscribe"}, "hub.verify_token": {s.app}, "hub.challenge": {"1158201444"}}
	response, err := http.Get(s.server.URL + providerAppEventsPath + "whatsapp/" + s.app + "?" + query.Encode())
	s.Require().NoError(err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	s.Require().NoError(err)
	return response.StatusCode, string(body)
}

// reached waits until the app's destination got exactly body, as the only request.
func (s *SharedProviderAppSuite) reached(app sharer, body []byte) {
	s.Require().Eventually(func() bool { return len(app.unhandled.requests()) > 0 }, settleFor, 10*time.Millisecond,
		"app %s got no event", app.customerID)
	s.Len(app.unhandled.requests(), 1)
	s.Equal(body, app.unhandled.requests()[0].body)
}

// reachedNone fails when any of apps gets an event within the time a dropped one is waited for.
func (s *SharedProviderAppSuite) reachedNone(apps ...sharer) {
	s.Never(func() bool {
		for _, app := range apps {
			if len(app.unhandled.requests()) > 0 {
				return true
			}
		}
		return false
	}, dropped, 20*time.Millisecond)
}

// errNotSigned is the answer to an event no secret verified, as base e34f75527 gave it for the one app that held the
// provider app.
var errNotSigned = ErrorDetail{Message: "the request is not signed by the provider", Type: "authentication", Code: "unauthenticated"}

func (s *SharedProviderAppSuite) secret() string {
	return "synthetic-app-secret-" + s.utils.uuid()
}

func (s *SharedProviderAppSuite) key() (string, ed25519.PrivateKey) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	return base64.StdEncoding.EncodeToString(public), private
}

// The control: with one app, the route answers as on base e34f75527, where the app held the provider app alone. Its
// own secret delivers to it; another secret is a 401.
func (s *SharedProviderAppSuite) TestOneAppGetsItsEventsAsOnBase() {
	secret := s.secret()
	only := s.share("whatsapp", secret)
	body := s.whatsapp()

	status, _ := s.deliverWhatsApp(body, secret)
	s.Equal(http.StatusOK, status)
	s.reached(only, body)

	status, failure := s.deliverWhatsApp(s.whatsapp(), s.secret())
	s.Equal(http.StatusUnauthorized, status)
	s.Equal(errNotSigned, failure)
	s.Len(only.unhandled.requests(), 1)
}

// Defect caught: the route takes the first app's record, so the event of the app that saved the id second is refused
// or goes to the first app.
func (s *SharedProviderAppSuite) TestAWhatsAppEventGoesOnlyToTheAppWhoseSecretVerifiesIt() {
	firstSecret, secondSecret := s.secret(), s.secret()
	first := s.share("whatsapp", firstSecret)
	second := s.share("whatsapp", secondSecret)
	toSecond, toFirst := s.whatsapp(), s.whatsapp()

	status, _ := s.deliverWhatsApp(toSecond, secondSecret)
	s.Require().Equal(http.StatusOK, status)
	s.reached(second, toSecond)
	s.reachedNone(first)

	status, _ = s.deliverWhatsApp(toFirst, firstSecret)
	s.Require().Equal(http.StatusOK, status)
	s.reached(first, toFirst)
	s.Len(second.unhandled.requests(), 1)
}

func (s *SharedProviderAppSuite) TestATelnyxEventGoesOnlyToTheAccountWhoseKeyVerifiesIt() {
	firstPublic, firstKey := s.key()
	secondPublic, secondKey := s.key()
	first := s.share("telnyx", firstPublic)
	second := s.share("telnyx", secondPublic)
	toSecond, toFirst := s.telnyx(), s.telnyx()

	status, _ := s.deliverTelnyx(toSecond, secondKey)
	s.Require().Equal(http.StatusOK, status)
	s.reached(second, toSecond)
	s.reachedNone(first)

	status, _ = s.deliverTelnyx(toFirst, firstKey)
	s.Require().Equal(http.StatusOK, status)
	s.reached(first, toFirst)
	s.Len(second.unhandled.requests(), 1)
}

func (s *SharedProviderAppSuite) TestAWhatsAppEventNoAppsSecretVerifiesIsRefused() {
	first := s.share("whatsapp", s.secret())
	second := s.share("whatsapp", s.secret())

	status, failure := s.deliverWhatsApp(s.whatsapp(), s.secret())

	s.Equal(http.StatusUnauthorized, status)
	s.Equal(errNotSigned, failure)
	s.reachedNone(first, second)
	s.NotContains(s.logged.String(), "provider_app="+s.app+" apps=", "no app's secret verified it")
}

func (s *SharedProviderAppSuite) TestATelnyxEventNoAccountsKeyVerifiesIsRefused() {
	firstPublic, _ := s.key()
	secondPublic, _ := s.key()
	first := s.share("telnyx", firstPublic)
	second := s.share("telnyx", secondPublic)
	_, stranger := s.key()

	status, failure := s.deliverTelnyx(s.telnyx(), stranger)

	s.Equal(http.StatusUnauthorized, status)
	s.Equal(errNotSigned, failure)
	s.reachedNone(first, second)
	s.NotContains(s.logged.String(), "provider_app="+s.app+" apps=", "no account's key verified it")
}

// Two apps that saved the same secret cannot be told apart, so neither gets the event. A third app's own secret still
// delivers. Defect caught: the event goes to whichever app is tried first, which may be the one that copied the secret.
func (s *SharedProviderAppSuite) TestAWhatsAppEventTheSecretsOfTwoAppsVerifyReachesNoApp() {
	shared, own := s.secret(), s.secret()
	first := s.share("whatsapp", shared)
	second := s.share("whatsapp", shared)
	third := s.share("whatsapp", own)

	status, failure := s.deliverWhatsApp(s.whatsapp(), shared)

	s.Equal(http.StatusUnauthorized, status)
	s.Equal(errNotSigned, failure)
	s.reachedNone(first, second, third)
	s.Contains(s.logged.String(), fmt.Sprintf(`level=WARN msg="refused a provider app's event that the secrets of several apps verify" `+
		"connector=whatsapp provider_app=%s apps=2", s.app))
	s.NotContains(s.logged.String(), shared)
	body := s.whatsapp()
	status, _ = s.deliverWhatsApp(body, own)
	s.Equal(http.StatusOK, status)
	s.reached(third, body)
}

func (s *SharedProviderAppSuite) TestATelnyxEventTheKeysOfTwoAccountsVerifyReachesNoApp() {
	public, key := s.key()
	first := s.share("telnyx", public)
	second := s.share("telnyx", public)

	status, failure := s.deliverTelnyx(s.telnyx(), key)

	s.Equal(http.StatusUnauthorized, status)
	s.Equal(errNotSigned, failure)
	s.reachedNone(first, second)
	s.Contains(s.logged.String(), fmt.Sprintf("connector=telnyx provider_app=%s apps=2", s.app))
}

// An event is tried against the 16 apps that saved the id first. Defects caught: no limit, so a request opens every
// app's secret, and a limit of one less or one more than 16.
func (s *SharedProviderAppSuite) TestAnEventIsTriedOnlyAgainstTheSixteenOldestApps() {
	secrets := make([]string, 17)
	for i := range secrets[:16] {
		secrets[i] = s.secret()
		s.put("whatsapp", secrets[i])
	}
	status, _ := s.deliverWhatsApp(s.whatsapp(), secrets[15])
	s.Equal(http.StatusOK, status, "the 16th app is tried")
	s.NotContains(s.logged.String(), "provider_app="+s.app+" tried=", "16 apps are all tried")

	secrets[16] = s.secret()
	s.put("whatsapp", secrets[16])
	status, failure := s.deliverWhatsApp(s.whatsapp(), secrets[16])
	s.Equal(http.StatusUnauthorized, status, "the 17th app is not tried")
	s.Equal(errNotSigned, failure)
	s.Contains(s.logged.String(), fmt.Sprintf(`level=WARN msg="more apps name this provider app than one request is tried against, `+
		`so the newest ones are skipped" connector=whatsapp provider_app=%s tried=16`, s.app))
}

// One app answers Meta's Verify Token check as on base e34f75527. With two, the check names no app, since the token
// is the provider app id they share, so it is refused.
func (s *SharedProviderAppSuite) TestAHandshakeIsAnsweredOnlyWhileOneAppAgreesWithIt() {
	s.put("whatsapp", s.secret())
	status, body := s.handshake()
	s.Require().Equal(http.StatusOK, status)
	s.Equal("1158201444", body)

	s.put("whatsapp", s.secret())
	status, body = s.handshake()

	s.Equal(http.StatusNotFound, status)
	var refused ErrorResponse
	s.Require().NoError(json.Unmarshal([]byte(body), &refused))
	s.Equal(ErrorDetail{Message: "this events URL does not agree to that handshake", Type: "not_found", Code: "not_found"}, refused.Error)
}

// A secret that does not open fails the request, as it did for the one app on base. The router does not skip that
// record and deliver to the next app whose secret verifies, since the app whose secret did not open may be the one the
// event is for.
func (s *SharedProviderAppSuite) TestASecretThatDoesNotOpenFailsTheEventAndTheHandshake() {
	first := s.share("whatsapp", s.secret())
	secret := s.secret()
	second := s.share("whatsapp", secret)
	_, err := s.store.GlobalDB().ExecContext(context.Background(), `UPDATE connector_oauth_clients AS target
SET signing_secret_sealed = source.signing_secret_sealed FROM connector_oauth_clients AS source
WHERE target.customer_id = ? AND source.customer_id = ? AND target.connector_id = 'whatsapp' AND source.connector_id = 'whatsapp'`,
		first.customerID, second.customerID)
	s.Require().NoError(err)

	status, failure := s.deliverWhatsApp(s.whatsapp(), secret)
	s.Equal(http.StatusInternalServerError, status)
	s.Equal("internal", string(failure.Type))
	s.reachedNone(first, second)

	status, _ = s.handshake()
	s.Equal(http.StatusInternalServerError, status)
}

func (s *SharedProviderAppSuite) TestADefinitionReadThatFailsFailsTheEventAndTheHandshake() {
	first := s.share("whatsapp", s.secret())
	secret := s.secret()
	second := s.share("whatsapp", secret)

	s.failFirstQueries(`"connector_definitions"`, 1)
	status, _ := s.deliverWhatsApp(s.whatsapp(), secret)
	s.Equal(http.StatusInternalServerError, status)
	s.reachedNone(first, second)

	s.failFirstQueries(`"connector_definitions"`, 1)
	status, _ = s.handshake()
	s.Equal(http.StatusInternalServerError, status)
}

func (s *SharedProviderAppSuite) TestAReadOfTheAppsThatFailsFailsTheEventAndTheHandshake() {
	secret := s.secret()
	only := s.share("whatsapp", secret)

	s.failFirstQueries(`"connector_oauth_clients"`, 1)
	status, _ := s.deliverWhatsApp(s.whatsapp(), secret)
	s.Equal(http.StatusInternalServerError, status)
	s.reachedNone(only)

	s.failFirstQueries(`"connector_oauth_clients"`, 1)
	status, _ = s.handshake()
	s.Equal(http.StatusInternalServerError, status)
}

// An app whose connector has no definition it can see is skipped, as on base e34f75527, where the one app that held
// the provider app got 404 for an event and 405 for a handshake. Defect caught: the missing definition fails the
// request with a 500.
func (s *SharedProviderAppSuite) TestAnAppWithoutADefinitionOfTheConnectorIsSkipped() {
	s.useApp(s.data.createApp())
	const gone = "gone_connector"
	sealed, err := s.sealer.SealWithAAD(s.secret(), providerAppAAD(s.customerID(), gone, s.app))
	s.Require().NoError(err)
	_, err = s.store.GlobalDB().ExecContext(context.Background(), `INSERT INTO connector_oauth_clients
    (customer_id, connector_id, registration, client_id, provider_app_id, signing_secret_sealed, signing_kek_version)
    VALUES (?, ?, 'customer', '', ?, ?, ?)`, s.customerID(), gone, s.app, sealed, s.sealer.CurrentVersion())
	s.Require().NoError(err)

	status, failure := s.post(gone, s.whatsapp(), http.Header{})
	s.Equal(http.StatusNotFound, status)
	s.Equal(errNoEvents, failure)

	response, err := http.Get(s.server.URL + providerAppEventsPath + gone + "/" + s.app + "?hub.mode=subscribe")
	s.Require().NoError(err)
	s.Require().NoError(response.Body.Close())
	s.Equal(http.StatusMethodNotAllowed, response.StatusCode)
}

// A connector whose verifier this router lacks takes no events, as on base e34f75527. The suite registers no
// standard_webhooks verifier, which linq names. Defect caught: the router verifies with a verifier it does not have.
func (s *SharedProviderAppSuite) TestAnEventOfAConnectorWhoseVerifierIsMissingIsNotFound() {
	s.put("linq", "whsec_"+s.utils.uuid())

	status, failure := s.post("linq", s.whatsapp(), http.Header{})

	s.Equal(http.StatusNotFound, status)
	s.Equal(errNoEvents, failure)
	s.Contains(s.logged.String(), `level=WARN msg="refused a connector event this deployment cannot verify" connector=linq verifier=standard_webhooks`)
}

// errNoEvents is the answer of a route that takes no events.
var errNoEvents = ErrorDetail{Message: "this connector takes no events here", Type: "not_found", Code: "not_found"}

// digits is a fresh run of digits, the shape of Meta's ids.
func (s *SharedProviderAppSuite) digits() string {
	var n [6]byte
	_, err := rand.Read(n[:])
	s.Require().NoError(err)
	return "1" + strconv.FormatUint(uint64(n[0])<<40|uint64(n[1])<<32|uint64(n[2])<<24|uint64(n[3])<<16|uint64(n[4])<<8|uint64(n[5]), 10)
}
