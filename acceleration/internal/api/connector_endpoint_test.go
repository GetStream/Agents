//go:build integration

package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/bearer"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/none"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/sources/mcp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// ConnectorEndpointSuite is a custom MCP connector whose endpoint a new revision moves. The
// endpoints are https://8.8.8.8/<path>, a public IP literal the create's own check takes
// without resolving anything, and every connector client dials the suite's one server
// whatever the address, so nothing leaves the machine.
type ConnectorEndpointSuite struct {
	RouterSuite
	server *httptest.Server
	// counted is how many requests reached /counted, an MCP server like /mcp.
	counted atomic.Int64
}

func TestConnectorEndpointSuite(t *testing.T) {
	runSuite(t, new(ConnectorEndpointSuite))
}

// SetupSuite serves an MCP server at /mcp, /moved and /counted, one that answers initialize alone at
// /lists-nothing, a server that asks for a credential at /needs-key, and a web server that is no MCP server at every other path.
func (s *ConnectorEndpointSuite) SetupSuite() {
	tools := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "crm", Version: "1"}, nil)
	tools.AddTool(&sdkmcp.Tool{Name: "lookup", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			return &sdkmcp.CallToolResult{}, nil
		})
	answering := sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return tools },
		// The suite's server listens on loopback and is dialed as 8.8.8.8, which go-sdk's DNS
		// rebinding protection answers 403.
		&sdkmcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true})
	s.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mcp", "/moved":
			answering.ServeHTTP(w, r)
		case "/counted":
			s.counted.Add(1)
			answering.ServeHTTP(w, r)
		case "/lists-nothing":
			// Answers initialize as an MCP server (MCP 2025-11-25, Lifecycle, «Initialization»)
			// and fails every other request, server/discover before it included.
			var call struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params struct {
					ProtocolVersion string `json:"protocolVersion"`
				} `json:"params"`
			}
			if json.NewDecoder(r.Body).Decode(&call) != nil || call.Method != "initialize" {
				http.Error(w, "no", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": call.ID, "result": map[string]any{
				"protocolVersion": call.Params.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{"name": "crm", "version": "1"},
			}})
		case "/busy":
			http.Error(w, "busy", http.StatusServiceUnavailable)
		case "/throttled":
			http.Error(w, "slow down", http.StatusTooManyRequests)
		case "/hangs-up":
			// Closes the connection before any answer, as a server that restarts does.
			connection, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = connection.Close()
			}
		case "/refuses-then-hangs-up":
			// Refuses whatever comes before initialize, then closes the connection on it, as a
			// server that restarts between two requests does.
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"initialize"`) {
				http.Error(w, "no", http.StatusMethodNotAllowed)
				return
			}
			connection, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = connection.Close()
			}
		case "/never-answers":
			// Holds the request until the client gives up on it.
			select {
			case <-r.Context().Done():
			case <-time.After(time.Minute):
			}
		case "/needs-key":
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)
		default:
			// What https://example.com/not-mcp answered the audit's initialize.
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		}
	}))
	s.T().Cleanup(s.server.Close)
	s.connectors = core.Registry{
		Schemes:     map[string]core.Scheme{bearer.Name: bearer.New(), none.Name: none.New()},
		ToolSources: map[string]core.ToolSource{mcp.Kind: mcp.New()},
	}
	listening := s.server.Listener.Addr().String()
	s.connectorHTTP = &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, listening)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // the suite's own server
	}}
	s.RouterSuite.SetupSuite()
}

func (s *ConnectorEndpointSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

// TestANewEndpointThatIsNoMCPServerIsRefusedAndTheRevisionStays: moving the endpoint to a URL
// that answers initialize with 405 is refused before a revision is stored, so no connection
// can be moved onto it, and the answer names the URL and none of what failed.
func (s *ConnectorEndpointSuite) TestANewEndpointThatIsNoMCPServerIsRefusedAndTheRevisionStays() {
	id := s.connector("https://8.8.8.8/mcp")

	status, payload := s.serverClient.call(http.MethodPost, "/v1/agents/connectors", s.body(id, "https://8.8.8.8/not-mcp"))

	var answered ErrorResponse
	s.Require().NoError(json.Unmarshal(payload, &answered), string(payload))
	s.Equal(http.StatusBadRequest, status)
	s.Equal("invalid_request", answered.Error.Code)
	s.Equal(`the endpoint "https://8.8.8.8/not-mcp" did not answer as an MCP server, so the connector "`+id+`" was not changed: check the URL`,
		answered.Error.Message)
	s.Equal(1, s.revision(id))
}

// TestANewEndpointThatIsAnMCPServerIsStored is the control: a server that answers initialize
// and lists its tools takes the move, as the next revision.
func (s *ConnectorEndpointSuite) TestANewEndpointThatIsAnMCPServerIsStored() {
	id := s.connector("https://8.8.8.8/mcp")

	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", s.body(id, "https://8.8.8.8/moved"), nil))

	s.Equal(2, s.revision(id))
}

// TestANewEndpointThatAsksForACredentialIsStored: the try sends none, and a server that
// answers 401 asks for one, which is what an MCP server behind a key or a sign-in answers.
func (s *ConnectorEndpointSuite) TestANewEndpointThatAsksForACredentialIsStored() {
	id := s.connector("https://8.8.8.8/mcp")

	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", s.body(id, "https://8.8.8.8/needs-key"), nil))

	s.Equal(2, s.revision(id))
}

// TestANewEndpointThatAnswersInitializeAsAnMCPServerIsStored: a server whose answer to
// initialize is an MCP server's is one, though it fails tools/list without a credential.
func (s *ConnectorEndpointSuite) TestANewEndpointThatAnswersInitializeAsAnMCPServerIsStored() {
	id := s.connector("https://8.8.8.8/mcp")

	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", s.body(id, "https://8.8.8.8/lists-nothing"), nil))

	s.Equal(2, s.revision(id))
}

// TestANewConnectorWhoseEndpointIsNoMCPServerIsRefusedAndNotStored: a first revision is tried
// as a moved endpoint is, so a URL that answers initialize with 405 leaves no connector behind.
func (s *ConnectorEndpointSuite) TestANewConnectorWhoseEndpointIsNoMCPServerIsRefusedAndNotStored() {
	id := "custom_e" + strings.ReplaceAll(s.utils.uuid(), "-", "")

	status, payload := s.serverClient.call(http.MethodPost, "/v1/agents/connectors", s.body(id, "https://8.8.8.8/not-mcp"))

	var answered ErrorResponse
	s.Require().NoError(json.Unmarshal(payload, &answered), string(payload))
	s.Equal(http.StatusBadRequest, status)
	s.Equal("invalid_request", answered.Error.Code)
	s.Equal(`the endpoint "https://8.8.8.8/not-mcp" did not answer as an MCP server, so the connector "`+id+`" was not created: check the URL`,
		answered.Error.Message)
	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+id, nil, nil))
}

// TestANewConnectorWhoseEndpointAsksForACredentialIsStored: a first revision at a server that
// answers 401 is taken, as a moved endpoint is.
func (s *ConnectorEndpointSuite) TestANewConnectorWhoseEndpointAsksForACredentialIsStored() {
	id := s.connector("https://8.8.8.8/needs-key")

	s.Equal(1, s.revision(id))
}

// TestANewConnectorWhoseEndpointAnswersInitializeAsAnMCPServerIsStored: a first revision at a
// server whose answer to initialize is an MCP server's is taken, as a moved endpoint is.
func (s *ConnectorEndpointSuite) TestANewConnectorWhoseEndpointAnswersInitializeAsAnMCPServerIsStored() {
	id := s.connector("https://8.8.8.8/lists-nothing")

	s.Equal(1, s.revision(id))
}

// TestANewConnectorWhoseEndpointAnswers503IsToldToTryAgain: a server that answers 5xx may
// answer as an MCP server later, so the refusal says to retry rather than to check the URL, and
// nothing is stored.
func (s *ConnectorEndpointSuite) TestANewConnectorWhoseEndpointAnswers503IsToldToTryAgain() {
	id := "custom_e" + strings.ReplaceAll(s.utils.uuid(), "-", "")

	status, answered := s.refused(s.body(id, "https://8.8.8.8/busy"))

	s.Equal(http.StatusServiceUnavailable, status)
	s.Equal("unavailable", answered.Code)
	s.Equal(`the endpoint "https://8.8.8.8/busy" answered 503, so the connector "`+id+`" was not created: try again`, answered.Message)
	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+id, nil, nil))
}

// TestAMovedEndpointThatAnswers429IsToldToTryAgain: the update path gives the same answer.
func (s *ConnectorEndpointSuite) TestAMovedEndpointThatAnswers429IsToldToTryAgain() {
	id := s.connector("https://8.8.8.8/mcp")

	status, answered := s.refused(s.body(id, "https://8.8.8.8/throttled"))

	s.Equal(http.StatusServiceUnavailable, status)
	s.Equal("unavailable", answered.Code)
	s.Equal(`the endpoint "https://8.8.8.8/throttled" answered 429, so the connector "`+id+`" was not changed: try again`, answered.Message)
	s.Equal(1, s.revision(id))
}

// TestANewConnectorWhoseEndpointHangsUpIsToldToTryAgain: a connection closed before any answer
// is a server that may be restarting.
func (s *ConnectorEndpointSuite) TestANewConnectorWhoseEndpointHangsUpIsToldToTryAgain() {
	id := "custom_e" + strings.ReplaceAll(s.utils.uuid(), "-", "")

	status, answered := s.refused(s.body(id, "https://8.8.8.8/hangs-up"))

	s.Equal(http.StatusServiceUnavailable, status)
	s.Equal("unavailable", answered.Code)
	s.Equal(`the endpoint "https://8.8.8.8/hangs-up" closed the connection before it answered, so the connector "`+id+`" was not created: try again`,
		answered.Message)
	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+id, nil, nil))
}

// TestANewConnectorWhoseEndpointHangsUpAfterARefusalIsToldToTryAgain: the last thing the server
// did decides, so a hang-up after an earlier 405 is still a hang-up.
func (s *ConnectorEndpointSuite) TestANewConnectorWhoseEndpointHangsUpAfterARefusalIsToldToTryAgain() {
	id := "custom_e" + strings.ReplaceAll(s.utils.uuid(), "-", "")

	status, answered := s.refused(s.body(id, "https://8.8.8.8/refuses-then-hangs-up"))

	s.Equal(http.StatusServiceUnavailable, status)
	s.Equal("unavailable", answered.Code)
	s.Equal(`the endpoint "https://8.8.8.8/refuses-then-hangs-up" closed the connection before it answered, so the connector "`+id+`" was not created: try again`,
		answered.Message)
}

// TestANewConnectorWhoseEndpointNeverAnswersIsToldToTryAgain: the source's startup timeout (10 s)
// cuts the try, which says the server did not answer in time. It waits for that timeout.
func (s *ConnectorEndpointSuite) TestANewConnectorWhoseEndpointNeverAnswersIsToldToTryAgain() {
	id := "custom_e" + strings.ReplaceAll(s.utils.uuid(), "-", "")

	status, answered := s.refused(s.body(id, "https://8.8.8.8/never-answers"))

	s.Equal(http.StatusServiceUnavailable, status)
	s.Equal("unavailable", answered.Code)
	s.Equal(`the endpoint "https://8.8.8.8/never-answers" did not answer in time, so the connector "`+id+`" was not created: try again`,
		answered.Message)
	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+id, nil, nil))
}

// refused posts body and reads the error it is answered with.
func (s *ConnectorEndpointSuite) refused(body map[string]any) (int, ErrorDetail) {
	status, payload := s.serverClient.call(http.MethodPost, "/v1/agents/connectors", body)
	var answered ErrorResponse
	s.Require().NoError(json.Unmarshal(payload, &answered), string(payload))
	return status, answered.Error
}

// connector stores a custom MCP connector of the test's app at endpoint, as revision 1.
func (s *ConnectorEndpointSuite) connector(endpoint string) string {
	id := "custom_e" + strings.ReplaceAll(s.utils.uuid(), "-", "")
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", s.body(id, endpoint), nil))
	s.Require().Equal(1, s.revision(id))
	return id
}

func (s *ConnectorEndpointSuite) body(id, endpoint string) map[string]any {
	return map[string]any{"id": id, "name": "Our CRM", "endpoint": endpoint, "schemes": []string{bearer.Name}}
}

func (s *ConnectorEndpointSuite) revision(id string) int {
	var read Connector
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+id, nil, &read))
	return read.Revision
}

// TestAnUpdateThatSendsTheSameEndpointKeepsTheRevisionAndReachesNoServer is the control of the
// update that leaves the endpoint out: re-sending the stored URL changes nothing.
func (s *ConnectorEndpointSuite) TestAnUpdateThatSendsTheSameEndpointKeepsTheRevisionAndReachesNoServer() {
	id := s.connector(countedEndpoint)
	connection := s.connectionTo(id)
	reached := s.counted.Load()

	var updated Connector
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", s.body(id, countedEndpoint), &updated))

	s.Equal(1, updated.Revision)
	s.Equal(1, s.revision(id))
	s.Equal(countedEndpoint, s.storedEndpoint(id))
	s.Equal(reached, s.counted.Load(), "the endpoint did not change, so no server is tried")
	s.Equal(ConnectionDefinitionStatus(store.DefinitionCurrent), s.definitionStatus(connection))
}

// TestAnUpdateWithoutTheEndpointThatChangesNothingKeepsTheRevisionAndReachesNoServer: the router
// never shows the endpoint, so an update that leaves it out reads as one that sends the stored URL.
func (s *ConnectorEndpointSuite) TestAnUpdateWithoutTheEndpointThatChangesNothingKeepsTheRevisionAndReachesNoServer() {
	id := s.connector(countedEndpoint)
	connection := s.connectionTo(id)
	reached := s.counted.Load()

	var updated Connector
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", s.withoutEndpoint(id), &updated))

	s.Equal(1, updated.Revision)
	s.Equal(1, s.revision(id))
	s.Equal(countedEndpoint, s.storedEndpoint(id))
	s.Equal(reached, s.counted.Load(), "the endpoint did not change, so no server is tried")
	s.Equal(ConnectionDefinitionStatus(store.DefinitionCurrent), s.definitionStatus(connection))
}

// TestAnUpdateWithoutTheEndpointThatChangesTheDescriptionKeepsTheEndpointAndTheConnection: a new
// description is a new revision at the stored URL, and a connection does not read the description.
func (s *ConnectorEndpointSuite) TestAnUpdateWithoutTheEndpointThatChangesTheDescriptionKeepsTheEndpointAndTheConnection() {
	id := s.connector(countedEndpoint)
	connection := s.connectionTo(id)
	reached := s.counted.Load()
	sent := s.withoutEndpoint(id)
	sent["description"] = "Looks up our customers."

	var updated Connector
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", sent, &updated))

	s.Equal(2, updated.Revision)
	s.Equal("Looks up our customers.", updated.Description)
	s.Equal(countedEndpoint, s.storedEndpoint(id))
	s.Equal(reached, s.counted.Load(), "the endpoint did not change, so no server is tried")
	s.Equal(ConnectionDefinitionStatus(store.DefinitionCurrent), s.definitionStatus(connection))
}

// TestAnUpdateWithoutTheEndpointThatChangesTheNameOutdatesAConnectionAsOneWithTheEndpointDoes: a
// connection reads the name, so both updates leave it outdated. The stored URL does not change.
func (s *ConnectorEndpointSuite) TestAnUpdateWithoutTheEndpointThatChangesTheNameOutdatesAConnectionAsOneWithTheEndpointDoes() {
	resent, left := s.connector(countedEndpoint), s.connector(countedEndpoint)
	resentConnection, leftConnection := s.connectionTo(resent), s.connectionTo(left)
	withEndpoint, withoutEndpoint := s.body(resent, countedEndpoint), s.withoutEndpoint(left)
	withEndpoint["name"], withoutEndpoint["name"] = "Our new CRM", "Our new CRM"

	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", withEndpoint, nil))
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", withoutEndpoint, nil))

	s.Equal(2, s.revision(left))
	s.Equal(countedEndpoint, s.storedEndpoint(left))
	s.Equal(ConnectionDefinitionStatus(store.DefinitionOutdated), s.definitionStatus(resentConnection))
	s.Equal(ConnectionDefinitionStatus(store.DefinitionOutdated), s.definitionStatus(leftConnection))
}

// TestAnUpdateWithoutTheEndpointCanMarkEveryToolReadOnly: read_only needs an MCP connector. The
// stored endpoint makes the update an MCP one, as the same URL sent again does.
func (s *ConnectorEndpointSuite) TestAnUpdateWithoutTheEndpointCanMarkEveryToolReadOnly() {
	resent, left := s.updatedBoth(func(sent map[string]any) { sent["read_only"] = true })

	s.Equal(2, left.Revision)
	s.Equal([]ConnectorSource{{Kind: ConnectorSourceKind(mcp.Kind), ReadOnly: true}}, left.ToolSources)
	s.Equal(resent.ToolSources, left.ToolSources)
	s.Equal(countedEndpoint, s.storedEndpoint(left.ID))
}

// TestAnUpdateWithoutTheEndpointCanMarkSomeToolsReadOnly: read_only_tools needs an MCP connector
// too.
func (s *ConnectorEndpointSuite) TestAnUpdateWithoutTheEndpointCanMarkSomeToolsReadOnly() {
	resent, left := s.updatedBoth(func(sent map[string]any) { sent["read_only_tools"] = []string{"lookup"} })

	s.Equal(2, left.Revision)
	s.Equal([]ConnectorSource{{Kind: ConnectorSourceKind(mcp.Kind), ReadOnlyTools: []string{"lookup"}}}, left.ToolSources)
	s.Equal(resent.ToolSources, left.ToolSources)
	s.Equal(countedEndpoint, s.storedEndpoint(left.ID))
}

// TestAnUpdateWithoutTheEndpointIsRefusedAChangeOutsideASyncAsOneWithItIs: check_changes compares
// the definition, so the stored URL makes the same definition as the URL sent again.
func (s *ConnectorEndpointSuite) TestAnUpdateWithoutTheEndpointIsRefusedAChangeOutsideASyncAsOneWithItIs() {
	resent, left := s.connector(countedEndpoint), s.connector(countedEndpoint)
	changed := func(sent map[string]any) map[string]any {
		sent["description"], sent["check_changes"], sent["sync_hash"] = "Looks up our customers.", true, "sha256:abc"
		return sent
	}

	resentStatus, resentAnswer := s.refused(changed(s.body(resent, countedEndpoint)))
	leftStatus, leftAnswer := s.refused(changed(s.withoutEndpoint(left)))

	s.Equal(http.StatusConflict, leftStatus)
	s.Equal(resentStatus, leftStatus)
	s.Equal(resentAnswer, leftAnswer)
	s.Equal(1, s.revision(left))
}

// TestAnUpdateWithoutTheEndpointStoresTheSyncHashAsOneWithItDoes: a sync of the same definition
// stores its hash on the latest revision, as the same sync that sends the URL does.
func (s *ConnectorEndpointSuite) TestAnUpdateWithoutTheEndpointStoresTheSyncHashAsOneWithItDoes() {
	resent, left := s.updatedBoth(func(sent map[string]any) { sent["sync_hash"] = "sha256:abc" })

	s.Equal(1, left.Revision)
	s.Equal("sha256:abc", left.SyncHash)
	s.Equal(resent.Revision, left.Revision)
	s.Equal(resent.SyncHash, left.SyncHash)
	s.Equal(countedEndpoint, s.storedEndpoint(left.ID))
}

// TestAnUpdateOfAnHTTPConnectorWithoutHTTPIsRefused: only an MCP connector keeps a URL that the
// update leaves out, so an http connector still needs http.
func (s *ConnectorEndpointSuite) TestAnUpdateOfAnHTTPConnectorWithoutHTTPIsRefused() {
	id := "custom_e" + strings.ReplaceAll(s.utils.uuid(), "-", "")
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", s.httpBody(id), nil))

	status, answered := s.refused(s.withoutEndpoint(id))

	s.Equal(http.StatusBadRequest, status)
	s.Equal(neitherEndpointNorHTTP, answered)
	s.Equal(1, s.revision(id))
}

// TestAnMCPConnectorUpdatedWithHTTPBecomesAnHTTPConnector: an update that sends http does not
// get the stored endpoint, since a connector cannot have both.
func (s *ConnectorEndpointSuite) TestAnMCPConnectorUpdatedWithHTTPBecomesAnHTTPConnector() {
	id := s.connector(countedEndpoint)
	reached := s.counted.Load()

	var updated Connector
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", s.httpBody(id), &updated))

	s.Equal(2, updated.Revision)
	stored, err := s.store.ConnectorDefinitions.Latest(context.Background(), s.customerID(), id)
	s.Require().NoError(err)
	s.Equal(map[string]string{core.SourceKindHTTP: "https://8.8.8.8/api"}, stored.Manifest.Endpoints)
	s.Equal(reached, s.counted.Load())
}

// TestABuiltInIDWithoutAnEndpointIsRefusedByItsPattern: a custom connector's ID must start with
// custom_, so a built-in's ID is refused before any stored endpoint is read.
func (s *ConnectorEndpointSuite) TestABuiltInIDWithoutAnEndpointIsRefusedByItsPattern() {
	status, answered := s.refused(s.withoutEndpoint("linear"))

	s.Equal(http.StatusBadRequest, status)
	pattern := "expected string to be custom_ then a lowercase letter, then up to 56 lowercase letters, digits or underscores"
	s.Equal(ErrorDetail{Message: "validation failed: " + pattern + " (body.id: linear)", Type: ErrorTypeInvalidRequest,
		Code: "validation_failed", DocURL: "https://getstream.io/agents/docs/api/errors/#validation_failed",
		ExceptionFields: map[string]string{"id": pattern}}, answered)
}

// TestAnotherAppsConnectorIDWithoutAnEndpointIsRefusedAsANewOne: an app never gets the endpoint of
// another app's connector. For this app the ID names a new connector, and a new one needs an endpoint.
func (s *ConnectorEndpointSuite) TestAnotherAppsConnectorIDWithoutAnEndpointIsRefusedAsANewOne() {
	id := s.connector(countedEndpoint)
	s.useApp(s.data.createApp())

	status, answered := s.refused(s.withoutEndpoint(id))

	s.Equal(http.StatusBadRequest, status)
	s.Equal(neitherEndpointNorHTTP, answered)
	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+id, nil, nil))
}

// TestAFailedReadOfTheStoredEndpointIsAFailureAndStoresNothing: without the stored endpoint the
// router cannot tell what the update means, so it stores nothing.
func (s *ConnectorEndpointSuite) TestAFailedReadOfTheStoredEndpointIsAFailureAndStoresNothing() {
	id := s.connector(countedEndpoint)
	sent := s.withoutEndpoint(id)
	sent["description"] = "Looks up our customers."
	s.failFirstQueries(id, 1)

	status, answered := s.refused(sent)

	s.Equal(http.StatusInternalServerError, status)
	s.Equal("something went wrong", answered.Message)
	s.Equal(1, s.revision(id))
	s.Equal(countedEndpoint, s.storedEndpoint(id))
}

// updatedBoth stores two connectors at countedEndpoint and updates each with change: the first
// with the endpoint sent again, the second without it. It returns both answers.
func (s *ConnectorEndpointSuite) updatedBoth(change func(sent map[string]any)) (resent, left Connector) {
	withEndpoint, withoutEndpoint := s.body(s.connector(countedEndpoint), countedEndpoint), s.withoutEndpoint(s.connector(countedEndpoint))
	change(withEndpoint)
	change(withoutEndpoint)
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", withEndpoint, &resent))
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connectors", withoutEndpoint, &left))
	return resent, left
}

// neitherEndpointNorHTTP is the answer to a new custom connector that sets neither endpoint nor http.
var neitherEndpointNorHTTP = ErrorDetail{Message: "you must set exactly one of endpoint and http", Type: ErrorTypeInvalidRequest,
	Code: "invalid_request", DocURL: "https://getstream.io/agents/docs/api/errors/#invalid_request"}

// countedEndpoint is the suite's MCP server that counts the requests it gets.
const countedEndpoint = "https://8.8.8.8/counted"

// withoutEndpoint is the body of an update of id that leaves the endpoint out.
func (s *ConnectorEndpointSuite) withoutEndpoint(id string) map[string]any {
	sent := s.body(id, "")
	delete(sent, "endpoint")
	return sent
}

// httpBody is the body of an http connector id with one tool.
func (s *ConnectorEndpointSuite) httpBody(id string) map[string]any {
	return map[string]any{"id": id, "name": "Our CRM", "schemes": []string{bearer.Name}, "http": map[string]any{
		"base_url": "https://8.8.8.8/api",
		"tools":    []map[string]any{{"name": "lookup", "description": "Looks up a customer.", "method": "GET", "path": "/customers"}},
	}}
}

// connectionTo is a pending app-owned connection to the connector id, on its latest revision.
func (s *ConnectorEndpointSuite) connectionTo(id string) string {
	var created Connection
	s.Require().Equal(http.StatusCreated, s.serverClient.do(http.MethodPost, "/v1/agents/connections",
		withScheme(appOwned(id), bearer.Name), &created))
	return created.ID
}

func (s *ConnectorEndpointSuite) definitionStatus(connection string) ConnectionDefinitionStatus {
	var read Connection
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connections/"+connection, nil, &read))
	return read.DefinitionStatus
}

// storedEndpoint is the MCP endpoint of the latest revision of id. No API answer shows it.
func (s *ConnectorEndpointSuite) storedEndpoint(id string) string {
	stored, err := s.store.ConnectorDefinitions.Latest(context.Background(), s.customerID(), id)
	s.Require().NoError(err)
	return stored.Manifest.Endpoints[core.SourceKindMCP]
}
