//go:build integration

package api

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"
	"testing/fstest"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/providers"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/oauth2code"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// A token export follows the connector's owners, as a consent and a credentials put do.

// An app connection made before its connector took only user connections exports no token, and
// its expired grant is not renewed for the export.
func (s *ConnectionTokenSuite) TestTheTokenOfAConnectionWhoseOwnerTheConnectorNoLongerTakesIsRefusedBeforeAnyRenewal() {
	connector, id := s.appConnectionDueForRenewal()
	s.Require().NoError(s.store.ConnectorDefinitions.Seed(context.Background(), fstest.MapFS{connector + ".yaml": {
		Data: []byte(strings.Replace(s.manifest(connector, oauth2code.Name), "revision: 1", "revision: 2", 1) + "owners: [user]\n"),
	}}))
	renewals := s.provider.Refreshes()

	status, failure := s.refusedExport(id)

	s.Equal(http.StatusConflict, status)
	s.Equal(ownerConflict(connector, "user"), failure)
	s.Equal(renewals, s.provider.Refreshes(), "the export asked for a renewal")
	s.Empty(s.exports(id))
}

// The control: for the same connection on a connector that still takes the app, the export asks
// the provider to renew the grant. The fake does not know the grant, so the answer is a 503.
func (s *ConnectionTokenSuite) TestAnExportForAConnectionTheConnectorStillTakesRenewsItsGrant() {
	_, id := s.appConnectionDueForRenewal()
	renewals := s.provider.Refreshes()

	status, failure := s.refusedExport(id)

	s.Equal(http.StatusServiceUnavailable, status)
	s.Equal("unavailable", failure.Code)
	s.Equal(renewals+1, s.provider.Refreshes())
	s.Empty(s.exports(id))
}

// An app slack connection made before slack took only user connections exports no token.
func (s *ConnectionTokenSuite) TestTheTokenOfAnAppConnectionToSlackIsRefused() {
	shipped, err := fs.ReadFile(providers.FS, "slack.yaml")
	s.Require().NoError(err)
	seedSlackAs(s.T(), s.store, withoutOwners(s.T(), string(shipped)), "slack", 10, "")
	old := store.ConnectorConnection{CustomerID: s.customerID(), ConnectorID: "slack", DefinitionRevision: 10,
		OwnerType: store.OwnerApp, AuthScheme: oauth2code.Name}
	s.Require().NoError(s.store.ConnectorConnections.Insert(context.Background(), s.connectors, &old))

	status, failure := s.refusedExport(old.ID)

	s.Equal(http.StatusConflict, status)
	s.Equal(ownerConflict("slack", "user"), failure)
	s.Empty(s.exports(old.ID))
}

// An export whose connector cannot be read exports nothing and says only that something went
// wrong, as a credentials put does.
func (s *ConnectionTokenSuite) TestAnExportWhoseConnectorCannotBeReadExportsNothing() {
	_, id := s.appConnectionDueForRenewal()
	renewals := s.provider.Refreshes()
	s.failFirstQueries(definitionsTable, 1)

	status, failure := s.refusedExport(id)

	s.Equal(http.StatusInternalServerError, status)
	s.Equal(ErrorDetail{Type: ErrorTypeInternal, Code: "internal_error", Message: "something went wrong"}, failure)
	s.Equal(renewals, s.provider.Refreshes(), "the export asked for a renewal")
	s.Empty(s.exports(id))
}

// appConnectionDueForRenewal is an app connection to a built-in at the fake whose manifest leaves
// owners out. Its grant, from the app's own client, has expired, so an export asks for a renewal first.
func (s *ConnectionTokenSuite) appConnectionDueForRenewal() (connector, id string) {
	connector = s.builtin(oauth2code.Name)
	s.putOwnClient(connector)
	id = s.connection(appOwned(connector))
	status, body := s.serverClient.call(http.MethodPut, "/v1/agents/connections/"+id+"/credentials",
		map[string]any{"expected_revision": 1, "values": map[string]string{
			oauth2code.SuppliedAccessToken: "the-access-token", oauth2code.SuppliedRefreshToken: "the-refresh-token",
			oauth2code.SuppliedExpiresAt: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), oauth2code.SuppliedScope: "chat:write"}})
	s.Require().Equal(http.StatusOK, status, string(body))
	return connector, id
}

// refusedExport asks for the token of the connection with ID id and returns the status and the error.
func (s *ConnectionTokenSuite) refusedExport(id string) (int, ErrorDetail) {
	status, payload := s.serverClient.call(http.MethodPost, tokenPath(id), nil)
	var answered ErrorResponse
	s.Require().NoError(json.Unmarshal(payload, &answered), string(payload))
	return status, answered.Error
}
