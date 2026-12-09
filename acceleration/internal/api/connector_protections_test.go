//go:build integration

package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/fakeprovider"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/bearer"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/oauth2code"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// customAtFake stores a custom connector of the test's app made by core.CustomManifest, the
// manifest createConnector stores, with its MCP endpoint at the fake and the fake's client as the
// app's own, changed by edit. The API refuses a loopback endpoint, so the test stores what the API
// would have. Its consent asks for openid, so the fake's id_token names who consented.
func (s *AuthorizationsSuite) customAtFake(edit func(*core.CustomConnector)) string {
	s.provider.Use(fakeprovider.OpenID)
	custom := core.CustomConnector{
		ID: "custom_fake" + strings.ReplaceAll(s.utils.uuid(), "-", ""), Name: "Fake",
		Endpoint: s.provider.URL + fakeprovider.PathMCP, Schemes: []string{oauth2code.Name}, Scopes: []string{"mcp", "openid"},
		Client: core.ClientPolicy{Registration: []core.ClientRegistrationMethod{core.ClientCustomer}, AuthMethod: core.AuthClientSecretPost},
	}
	edit(&custom)
	manifest, err := core.CustomManifest(custom)
	s.Require().NoError(err)
	_, err = s.store.ConnectorDefinitions.Revise(context.Background(), s.customerID(), manifest)
	s.Require().NoError(err)
	return s.withFakeClient(custom.ID)
}

// appConnection is a pending app-owned connection to connector.
func (s *AuthorizationsSuite) appConnection(connector string) string {
	var created Connection
	s.Require().Equal(http.StatusCreated, s.serverClient.do(http.MethodPost, "/v1/agents/connections", appOwned(connector), &created))
	return created.ID
}

// An owner's consent at a custom connector with owner_email connects when the account that signs in
// has the email the backend said, and another person's is refused with nothing stored.
func (s *AuthorizationsSuite) TestACustomConnectorWithOwnerEmailRefusesAnotherPersonsAccount() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.OwnerEmail = true })
	alice, bob := s.data.createUser(), s.data.createUser()
	refused, connected := s.ownersConnection(connector, alice), s.ownersConnection(connector, bob)

	s.Equal(s.landing(refused, consentAccountMismatch), s.finishAsWithEmail(alice, refused, "alice@fake.example"))
	s.Equal(s.landing(connected, consentConnected), s.finishAsWithEmail(bob, connected, s.provider.Email()))

	s.assertNothingStored(refused)
	stored, err := s.store.ConnectorConnections.Get(context.Background(), s.customerID(), connected)
	s.Require().NoError(err)
	s.Equal(s.provider.Email(), stored.Metadata["email"])
}

// A custom connector whose identity is the id_token's sub keeps the account it connected: a
// reconnect that signs in to another account is refused and the grant stays.
func (s *AuthorizationsSuite) TestACustomConnectorWithAnIdentityRefusesAReconnectToAnotherAccount() {
	id := s.appConnection(s.customAtFake(func(c *core.CustomConnector) { c.Identity = []string{"sub"} }))
	s.connect(id)
	connected := s.get(id)
	s.Require().NotEmpty(connected.AccountID)
	s.provider.SwitchAccount()

	b := s.browser()
	finished := b.finish(s.consent(b.handOff(s.start(id))))

	s.Equal(s.landing(id, consentAccountMismatch), finished.Header.Get("Location"))
	kept := s.get(id)
	s.Equal(connected.AccountID, kept.AccountID)
	s.Equal(connected.Revision, kept.Revision, "the credentials were not replaced")
}

// A provider that sends no id_token cannot prove the account an identity names, so the consent
// fails and the connection stays pending with no account id.
func (s *AuthorizationsSuite) TestACustomConnectorWithAnIdentityAtAProviderWithoutAnIDTokenConnectsNothing() {
	id := s.appConnection(s.customAtFake(func(c *core.CustomConnector) { c.Identity = []string{"sub"} }))
	s.provider.Use()

	b := s.browser()
	finished := b.finish(s.consent(b.handOff(s.start(id))))

	s.Equal(s.landing(id, consentFailed), finished.Header.Get("Location"))
	pending := s.get(id)
	s.Equal(ConnectionStatus(store.ConnectionPending), pending.Status)
	s.Empty(pending.AccountID)
}

// Nor can it prove the email owner_email compares, so the owner's consent stores nothing.
func (s *AuthorizationsSuite) TestACustomConnectorWithOwnerEmailAtAProviderWithoutAnIDTokenConnectsNothing() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.OwnerEmail = true })
	s.provider.Use()
	owner := s.data.createUser()
	id := s.ownersConnection(connector, owner)

	s.Equal(s.landing(id, consentFailed), s.finishAsWithEmail(owner, id, s.provider.Email()))

	s.assertNothingStored(id)
}

// The control: the same custom connector without an identity has no account to keep, so the
// reconnect connects whoever signs in.
func (s *AuthorizationsSuite) TestACustomConnectorWithoutAnIdentityReconnectsAnyAccount() {
	id := s.appConnection(s.customAtFake(func(*core.CustomConnector) {}))
	s.connect(id)
	s.provider.SwitchAccount()

	s.connect(id)

	s.Empty(s.get(id).AccountID)
}

// A custom connector sets no revoke endpoint, so a delete revokes at the revocation_endpoint of
// the authorization server's metadata, which the consent found, and the refresh token the router
// held is refused after it.
func (s *AuthorizationsSuite) TestDeletingAConnectionOfACustomConnectorWithRevokeOnDeleteEndsItsGrant() {
	id := s.appConnection(s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true }))
	s.connect(id)
	stored, manifest := s.held(id)
	s.Require().NotContains(manifest.Endpoints, "revoke")
	before := s.provider.Hits(fakeprovider.PathRevoke)

	s.Require().Equal(http.StatusNoContent, s.serverClient.do(http.MethodDelete, "/v1/agents/connections/"+id, nil, nil))

	s.Equal(before+1, s.provider.Hits(fakeprovider.PathRevoke))
	var refused *core.OutcomeError
	s.Require().ErrorAs(s.renew(stored, manifest), &refused)
	s.Equal(core.OutcomeInvalidGrant, refused.Outcome.Kind)
}

// The control: without revoke_on_delete the delete sends nothing, and the held token still renews.
func (s *AuthorizationsSuite) TestDeletingAConnectionOfACustomConnectorWithoutRevokeOnDeleteLeavesItsGrant() {
	id := s.appConnection(s.customAtFake(func(*core.CustomConnector) {}))
	s.connect(id)
	stored, manifest := s.held(id)
	before := s.provider.Hits(fakeprovider.PathRevoke)

	s.Require().Equal(http.StatusNoContent, s.serverClient.do(http.MethodDelete, "/v1/agents/connections/"+id, nil, nil))

	s.Equal(before, s.provider.Hits(fakeprovider.PathRevoke))
	s.NoError(s.renew(stored, manifest))
}

// A forced delete of a custom connector with revoke_on_delete revokes the grant of each connection
// it drops, before the connector's definitions and OAuth client go with it.
func (s *AuthorizationsSuite) TestAForcedDeleteOfACustomConnectorWithRevokeOnDeleteEndsItsGrants() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	id := s.appConnection(connector)
	s.connect(id)
	before, revoked := s.provider.Hits(fakeprovider.PathRevoke), len(s.provider.Revoked())

	s.Require().Equal(http.StatusNoContent, s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector+"?force=true", nil, nil))

	s.Equal(before+1, s.provider.Hits(fakeprovider.PathRevoke))
	s.Equal([]string{"refresh_token"}, s.provider.Revoked()[revoked:])
	s.Empty(s.logged.lines(revokeFailed, id))
}

// The control: a forced delete of a custom connector without revoke_on_delete sends no revoke.
func (s *AuthorizationsSuite) TestAForcedDeleteOfACustomConnectorWithoutRevokeOnDeleteLeavesItsGrants() {
	connector := s.customAtFake(func(*core.CustomConnector) {})
	s.connect(s.appConnection(connector))
	before, revoked := s.provider.Hits(fakeprovider.PathRevoke), len(s.provider.Revoked())

	s.Require().Equal(http.StatusNoContent, s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector+"?force=true", nil, nil))

	s.Equal(before, s.provider.Hits(fakeprovider.PathRevoke))
	s.Len(s.provider.Revoked(), revoked)
}

// A delete that is not forced is refused while the connector has a connection, and revokes nothing.
func (s *AuthorizationsSuite) TestAnUnforcedDeleteOfACustomConnectorWithRevokeOnDeleteRevokesNothing() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	s.connect(s.appConnection(connector))
	before := s.provider.Hits(fakeprovider.PathRevoke)

	s.Require().Equal(http.StatusConflict, s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector, nil, nil))

	s.Equal(before, s.provider.Hits(fakeprovider.PathRevoke))
}

// A consent at a custom connector with refresh_ttl_seconds records when its refresh token expires.
func (s *AuthorizationsSuite) TestAConsentAtACustomConnectorWithARefreshTTLKnowsWhenItsRefreshTokenExpires() {
	expiring := s.appConnection(s.customAtFake(func(c *core.CustomConnector) { c.RefreshTTL = core.Duration(720 * time.Hour) }))
	unknown := s.appConnection(s.customAtFake(func(*core.CustomConnector) {}))

	s.connect(expiring)
	s.connect(unknown)

	granted := s.connectorAudit(expiring)
	s.Require().Len(granted, 1)
	s.Require().NotNil(granted[0].Credential)
	s.Require().NotNil(granted[0].Credential.RefreshExpiresAt)
	s.WithinDuration(time.Now().Add(720*time.Hour), *granted[0].Credential.RefreshExpiresAt, time.Minute)
	without := s.connectorAudit(unknown)
	s.Require().Len(without, 1)
	s.Require().NotNil(without[0].Credential)
	s.Nil(without[0].Credential.RefreshExpiresAt, "a connector without refresh_ttl_seconds does not say")
}

// customConnectorTo stores a custom connector of the test's app made by core.CustomManifest, changed
// by edit. A config save reads only the manifest, so its endpoint is never reached.
func (s *ConfigsSuite) customConnectorTo(edit func(*core.CustomConnector)) string {
	custom := core.CustomConnector{ID: "custom_t" + strings.ReplaceAll(s.utils.uuid(), "-", ""), Name: "Records",
		Endpoint: "https://8.8.8.8/mcp", Schemes: []string{"oauth2_code"},
		Client: core.ClientPolicy{Registration: []core.ClientRegistrationMethod{core.ClientDCR}}, Sensitive: true}
	edit(&custom)
	manifest, err := core.CustomManifest(custom)
	s.Require().NoError(err)
	_, err = s.store.ConnectorDefinitions.Revise(context.Background(), s.customerID(), manifest)
	s.Require().NoError(err)
	return custom.ID
}

// A sensitive custom connector beside another connector's write tool is refused with a 400 naming
// both, as a sensitive built-in is.
func (s *ConfigsSuite) TestASensitiveCustomConnectorBesideAWriteToolIsRefused() {
	records := s.customConnectorTo(func(c *core.CustomConnector) { c.ReadOnly = true })

	status, failure := s.serverClient.failure(http.MethodPost, "/v1/agents/configs", map[string]any{
		"name": "athena", "connectors": []map[string]any{sessionGranting(records, "records", "lookup"),
			sessionGitHubGranting("code", "create_issue")},
	})

	s.Equal(http.StatusBadRequest, status)
	s.Contains(failure, `connector binding "records" binds "`+records+`", whose tools read private data, `+
		`and connector binding "code" can send data out with no person's approval`)
}

// A sensitive custom connector's own tools sit beside it once read_only or read_only_tools says
// they only read; without either, the tool may write and the config is refused.
func (s *ConfigsSuite) TestASensitiveCustomConnectorsOwnReadOnlyToolsAreAccepted() {
	readOnly := s.customConnectorTo(func(c *core.CustomConnector) { c.ReadOnly = true })
	named := s.customConnectorTo(func(c *core.CustomConnector) { c.ReadOnlyTools = []string{"lookup"} })
	writes := s.customConnectorTo(func(*core.CustomConnector) {})

	s.createConfig(map[string]any{"name": "read-only", "connectors": []map[string]any{sessionGranting(readOnly, "records", "lookup")}})
	s.createConfig(map[string]any{"name": "named", "connectors": []map[string]any{sessionGranting(named, "records", "lookup")}})
	status, failure := s.serverClient.failure(http.MethodPost, "/v1/agents/configs", map[string]any{
		"name": "writes", "connectors": []map[string]any{sessionGranting(writes, "records", "lookup")}})
	namedOther, otherFailure := s.serverClient.failure(http.MethodPost, "/v1/agents/configs", map[string]any{
		"name": "named-other", "connectors": []map[string]any{sessionGranting(named, "records", "update")}})

	s.Equal(http.StatusBadRequest, status)
	s.Contains(failure, `connector binding "records" can send data out`)
	s.Equal(http.StatusBadRequest, namedOther, "a tool read_only_tools does not name may write")
	s.Contains(otherFailure, `connector binding "records" can send data out`)
}

// A config saved before its custom connector turned sensitive is not changed, but it opens no
// session while it binds a tool that may send data out: a session runs the check again.
func (s *SessionConnectorsSuite) TestAConfigSavedBeforeItsCustomConnectorTurnedSensitiveOpensNoSession() {
	id := "custom_records" + strings.ReplaceAll(s.utils.uuid(), "-", "")
	connector := map[string]any{"id": id, "name": "Records", "endpoint": "https://8.8.8.8/mcp", "schemes": []string{bearer.Name}}
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", connector, nil))
	config := s.config(sessionGranting(id, "records", "lookup"), sessionGitHubGranting("code", "create_issue"))
	opened := s.client.createSession(s.session(config, nil))
	s.client.stopSession(opened.Id)
	connector["sensitive"], connector["read_only"] = true, true

	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", connector, nil))

	var kept AgentConfig
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/configs/"+config, nil, &kept))
	s.Require().NotNil(kept.Connectors)
	s.Len(*kept.Connectors, 2, "the config keeps both bindings")
	status, refused := s.refusedAs(s.serverClient.actingFor(s.client), http.MethodPost, "/v1/agents/sessions", s.session(config, nil))
	s.Equal(http.StatusBadRequest, status)
	s.Contains(refused.Message, `connector binding "records" binds "`+id+`", whose tools read private data`)
}
