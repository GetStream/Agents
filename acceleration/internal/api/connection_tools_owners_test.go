//go:build integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/fakeprovider"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/bearer"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// A validate follows the connector's owners, as a token export and a consent do.

// An app connection made before its connector took only user connections is not validated, so
// the provider is not asked.
func (s *ConnectionToolsSuite) TestAValidateOfAnAppConnectionTheConnectorNoLongerTakesIsRefusedAndAsksNothing() {
	connector := s.connector(bearer.Name, "")
	id := s.connectionTo(connector)
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/connections/"+id+"/credentials", s.bearerToken(1, s.token), nil))
	s.reviseOwners(connector, store.OwnerUser)
	hits := s.provider.Hits(fakeprovider.PathMCP)

	status, failure := s.refusedValidate(s.serverClient, id)

	s.Equal(http.StatusConflict, status)
	s.Equal(ownerConflict(connector, store.OwnerUser), failure)
	s.Equal(hits, s.provider.Hits(fakeprovider.PathMCP))
	s.Nil(s.get(id).LastValidation)
}

// A user's connection to a connector that now takes only app connections is not validated either,
// even for a backend acting for that user.
func (s *ConnectionToolsSuite) TestAValidateOfAUserConnectionTheConnectorNoLongerTakesIsRefusedAndAsksNothing() {
	alice := s.data.createUser()
	asAlice := s.serverClient.actingFor(alice)
	connector := s.connector(bearer.Name, "")
	var created Connection
	s.Require().Equal(http.StatusCreated, asAlice.do(http.MethodPost, "/v1/agents/connections", userOwned(connector, alice), &created))
	s.Require().Equal(http.StatusOK, asAlice.do(http.MethodPut, "/v1/agents/connections/"+created.ID+"/credentials", s.bearerToken(1, s.token), nil))
	s.reviseOwners(connector, store.OwnerApp)
	hits := s.provider.Hits(fakeprovider.PathMCP)

	status, failure := s.refusedValidate(asAlice, created.ID)

	s.Equal(http.StatusConflict, status)
	s.Equal(ownerConflict(connector, store.OwnerApp), failure)
	s.Equal(hits, s.provider.Hits(fakeprovider.PathMCP))
}

// The control: a later revision that still takes the app validates the connection as before.
func (s *ConnectionToolsSuite) TestAValidateOfAnAppConnectionTheConnectorStillTakesListsItsTools() {
	connector := s.connector(bearer.Name, "")
	id := s.connectionTo(connector)
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/connections/"+id+"/credentials", s.bearerToken(1, s.token), nil))
	s.reviseOwners(connector, store.OwnerApp)

	s.Equal(validationConnected, string(s.validate(id).Status))
	s.Equal([]string{"echo", "fail"}, s.toolNames(id))
}

// A validate whose connector cannot be read for the owner check says only that something went
// wrong, and the provider is not asked.
func (s *ConnectionToolsSuite) TestAValidateWhoseOwnerCheckCannotReadTheConnectorAsksNothing() {
	id := s.connected(bearer.Name)
	hits := s.provider.Hits(fakeprovider.PathMCP)
	s.failFirstQueries(definitionsTable, 1)

	status, failure := s.refusedValidate(s.serverClient, id)

	s.Equal(http.StatusInternalServerError, status)
	s.Equal(internalFailure, failure)
	s.Equal(hits, s.provider.Hits(fakeprovider.PathMCP))
}

// A validate of a connection whose internal connector the app no longer sees answers as it did
// before the owner rule: the credential cannot be read, so the validate failed.
func (s *ConnectionToolsSuite) TestAValidateOfAConnectionToAConnectorTheAppNoLongerSeesFailsAsBefore() {
	s.useApp(s.data.createAppAdmitting(store.AppSettings{InternalConnectors: new(true)}))
	id := s.connectionTo(s.internalConnector())
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/connections/"+id+"/credentials", s.bearerToken(1, s.token), nil))
	s.dropInternalConnectors()

	validation := s.validate(id)

	s.Equal(validationFailed, string(validation.Status))
	s.Equal("the router cannot validate the connection because of an internal error: try again later", validation.Error)
}

// A token saved for a connection whose internal connector the app no longer sees answers as it did
// before the owner rule: a 500, and the saved token stays as it was.
func (s *ConnectionToolsSuite) TestANewTokenForAConnectionToAConnectorTheAppNoLongerSeesAnswersAsBefore() {
	s.useApp(s.data.createAppAdmitting(store.AppSettings{InternalConnectors: new(true)}))
	id := s.connectionTo(s.internalConnector())
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/connections/"+id+"/credentials", s.bearerToken(1, s.token), nil))
	s.dropInternalConnectors()

	status, payload := s.serverClient.call(http.MethodPut, "/v1/agents/connections/"+id+"/credentials", s.bearerToken(2, s.token))

	s.Equal(http.StatusInternalServerError, status, string(payload))
	var answered ErrorResponse
	s.Require().NoError(json.Unmarshal(payload, &answered), string(payload))
	s.Equal(internalFailure, answered.Error)
}

// internalConnector stores a bearer connector of the app's own that only an internal app sees. It
// is the app's own, so no other test's app lists it.
func (s *ConnectionToolsSuite) internalConnector() string {
	id := "custom_tools" + strings.ReplaceAll(s.utils.uuid(), "-", "")
	manifest, err := core.ParseManifest([]byte(s.manifest(id, 1, bearer.Name, "") + "internal: true\n"))
	s.Require().NoError(err)
	_, err = s.store.ConnectorDefinitions.Revise(context.Background(), s.customerID(), manifest)
	s.Require().NoError(err)
	return id
}

// reviseOwners stores revision 2 of the app's own connector, a bearer one with no more tools,
// taking only owner.
func (s *ConnectionToolsSuite) reviseOwners(connector, owner string) {
	manifest, err := core.ParseManifest([]byte(s.manifest(connector, 2, bearer.Name, "") + "owners: [" + owner + "]\n"))
	s.Require().NoError(err)
	_, err = s.store.ConnectorDefinitions.Revise(context.Background(), s.customerID(), manifest)
	s.Require().NoError(err)
}

// refusedValidate validates the connection with ID id as the client as, and returns the status
// and the error.
func (s *ConnectionToolsSuite) refusedValidate(as *testClient, id string) (int, ErrorDetail) {
	status, payload := as.call(http.MethodPost, "/v1/agents/connections/"+id+"/validate", nil)
	var answered ErrorResponse
	s.Require().NoError(json.Unmarshal(payload, &answered), string(payload))
	return status, answered.Error
}
