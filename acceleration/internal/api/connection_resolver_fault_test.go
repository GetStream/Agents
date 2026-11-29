//go:build integration

package api

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/bearer"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/oauth2code"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// TestAResolverFaultIsAnsweredAndStoredAsAFixedSentence: a validate whose resolver failed on the
// router's side (here the store holds no definition for the revision the connection reads) says
// so in a fixed sentence, in the answer and in the last validation GET shows. The store's own
// text goes to the request log with the request id.
func (s *ConnectionToolsSuite) TestAResolverFaultIsAnsweredAndStoredAsAFixedSentence() {
	id := s.connected(bearer.Name)
	_, err := s.store.GlobalDB().ExecContext(s.T().Context(),
		"UPDATE connector_connections SET definition_revision = 99 WHERE id = ?", id)
	s.Require().NoError(err)

	response := s.serverClient.raw(http.MethodPost, "/v1/agents/connections/"+id+"/validate", nil)
	read, err := io.ReadAll(response.Body)
	s.Require().NoError(err)
	var validation ConnectionValidation
	s.Require().NoError(json.Unmarshal(read, &validation), string(read))

	s.Equal(http.StatusOK, response.StatusCode, string(read))
	s.Equal(validationFailed, string(validation.Status))
	s.Equal(connectionFault, validation.Error)
	s.NotContains(string(read), "store:")
	got := s.get(id)
	s.Equal(ConnectionStatus(store.ConnectionConnected), got.Status)
	s.Require().NotNil(got.LastValidation)
	s.Equal(validationFailed, string(got.LastValidation.Status))
	s.Equal(connectionFault, got.LastValidation.Error)
	requestID := response.Header.Get(RequestIDHeader)
	served := func() string { return lineWith(s.logged, `msg="served a request"`, " request_id="+requestID) }
	s.Require().Eventually(func() bool { return served() != "" }, 5*time.Second, 20*time.Millisecond)
	s.Contains(served(), "no such connector definition", "the log keeps the cause")
}

// TestAConnectionThatNeedsAReconnectKeepsItsAnswer is the control for the fixed sentence: an
// OAuth connection on a revision a later one marked broken fails with the resolver's own
// sentence, which tells the person to reconnect. The text is what base d734ca0bb answered
// (probe: the validate of this connection).
func (s *ConnectionToolsSuite) TestAConnectionThatNeedsAReconnectKeepsItsAnswer() {
	connector := s.builtin(oauth2code.Name, 1, "")
	id := s.connectionTo(connector)
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/connections/"+id+"/credentials", s.importedGrant(s.token, "chat:write"), nil))
	s.builtin(oauth2code.Name, 2, brokenFirst)

	validation := s.validate(id)

	s.Equal(validationFailed, string(validation.Status))
	s.Equal("resolver: the connection is not connected: revision 1 of "+connector+" is broken (reads the wrong path); reconnect it", validation.Error)
}

// TestAProviderFailureKeepsTheProvidersWordsInTheAnswer is the control for the fixed sentence:
// what the provider answered to the listing is no router fault, so the validate says it as on base
// d734ca0bb (probe: the validate of this connection).
func (s *ConnectionToolsSuite) TestAProviderFailureKeepsTheProvidersWordsInTheAnswer() {
	id := s.connected(bearer.Name)
	s.answerMCP(http.StatusServiceUnavailable)

	validation := s.validate(id)

	s.Equal(validationFailed, string(validation.Status))
	said := "mcp: connect to " + s.get(id).ConnectorID + `: calling "initialize": rejected by transport: sending "initialize": Service Unavailable`
	s.Equal(said, validation.Error)
	s.Equal(said, s.get(id).LastValidation.Error)
}
