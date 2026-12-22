//go:build integration

package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing/fstest"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/bearer"
	httpsource "github.com/GetStream/Vision-Agents/acceleration/internal/connectors/sources/http"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/sources/mcp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/toolchanges/toolchangestest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// TestAValidateReportsNoChangedToolStreamApprovedAsListed: the provider lists echo and fail at
// another digest than their pins, and revision 2 approves echo as listed. Only fail is left for
// the app to approve, and only fail is counted. The connection stays on revision 1, which reads
// as revision 2.
func (s *ConnectionToolsSuite) TestAValidateReportsNoChangedToolStreamApprovedAsListed() {
	id := s.builtInConnected()
	s.validate(id)
	listed := s.listedDigests(id)
	s.pin(id, map[string]string{"fail": "pinned-before-it-changed", "echo": "pinned-before-it-changed"})
	s.seedApproval(2, "", "    tools:\n      - name: echo\n        approved_digests: ["+listed["echo"]+"]\n")

	validation := s.validate(id)

	s.Equal(validationNeedsReapproval, string(validation.Status))
	s.Equal([]string{"fail"}, validation.ChangedTools)
	s.Equal(map[string]map[string]any{s.builtinID + "/fail": {"value": 1.0, "increase": 1.0}}, toolchangestest.Held(s.builtinID))
	connection := s.get(id)
	s.Equal(1, connection.DefinitionRevision)
	s.Equal(ConnectionDefinitionStatus(store.DefinitionCurrent), connection.DefinitionStatus)
}

// TestAValidateApprovesEveryListedToolStreamApproved: every tool of the provider changed and
// revision 2 approves each as listed, so none is left for the app to approve, not only the first
// one listed.
func (s *ConnectionToolsSuite) TestAValidateApprovesEveryListedToolStreamApproved() {
	id := s.builtInConnected()
	s.validate(id)
	listed := s.listedDigests(id)
	s.Require().Greater(len(listed), 1)
	pins := map[string]string{}
	rules := "    tools:\n"
	for name, digest := range listed {
		pins[name] = "pinned-before-it-changed"
		rules += "      - name: " + name + "\n        approved_digests: [" + digest + "]\n"
	}
	s.pin(id, pins)
	s.seedApproval(2, "", rules)

	validation := s.validate(id)

	s.Equal(validationConnected, string(validation.Status))
	s.Empty(validation.ChangedTools)
	s.Equal(ConnectionDefinitionStatus(store.DefinitionCurrent), s.get(id).DefinitionStatus)
}

// TestAValidateMasksTheConnectionsCapturedValueBeforeTheApprovedCheck: the connection's user_id
// is a word of echo's description, so Stream approved echo with {metadata.user_id} in its place.
// Defect caught: the raw description compared, which no approval fits.
func (s *ConnectionToolsSuite) TestAValidateMasksTheConnectionsCapturedValueBeforeTheApprovedCheck() {
	const capture = "capture:\n  - name: user_id\n    from: token_response\n    path: $.user_id\n"
	s.builtinID = toolchangestest.NewConnectorID()
	s.seedApproval(1, capture, "")
	id := s.connectionTo(s.builtinID)
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/connections/"+id+"/credentials", s.bearerToken(1, s.token), nil))
	_, err := s.store.GlobalDB().NewUpdate().Table("connector_connections").Set("metadata = ?", `{"user_id":"Returns"}`).
		Where("id = ?", id).Exec(context.Background())
	s.Require().NoError(err)
	s.validate(id)
	var tools ConnectionTools
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connections/"+id+"/tools", nil, &tools))
	index := slices.IndexFunc(tools.Tools, func(tool ConnectionTool) bool { return tool.Name == "echo" })
	s.Require().GreaterOrEqual(index, 0)
	echo := tools.Tools[index]
	s.Require().True(strings.HasPrefix(echo.Description, "Returns "))
	masked, err := mcp.ToolSchemaDigest(&mcpsdk.Tool{Name: echo.Name,
		Description: strings.Replace(echo.Description, "Returns", "{metadata.user_id}", 1), InputSchema: echo.InputSchema})
	s.Require().NoError(err)
	s.pin(id, map[string]string{"echo": "pinned-before-it-changed"})
	s.seedApproval(2, capture, "    masked_captures: [user_id]\n    tools:\n      - name: echo\n        approved_digests: ["+masked+"]\n")

	validation := s.validate(id)

	s.Equal(validationConnected, string(validation.Status))
	s.Empty(validation.ChangedTools)
}

// TestAValidateReportsAnHTTPToolWhoseNameALaterRevisionApprovesAsChanged: revision 1 writes
// read_thing as a tool of an http source, and revision 2 has no http source and approves an
// mcp tool of that name at the digest of read_thing's name, description and schema. The http tool
// is no mcp tool, so it stays changed, as on base, while echo, approved beside it, is not.
func (s *ConnectionToolsSuite) TestAValidateReportsAnHTTPToolWhoseNameALaterRevisionApprovesAsChanged() {
	s.connectors.ToolSources[httpsource.Kind] = httpsource.New()
	s.T().Cleanup(func() { delete(s.connectors.ToolSources, httpsource.Kind) })
	s.builtinID = toolchangestest.NewConnectorID()
	manifest := strings.Replace(s.manifest(s.builtinID, 1, bearer.Name, ""), "tool_sources:\n  - kind: mcp\n    endpoint: mcp\n",
		"tool_sources:\n  - kind: mcp\n    endpoint: mcp\n  - kind: http\n    endpoint: api_base\n    http_tools:\n"+
			"      - name: read_thing\n        description: Read a thing.\n        method: GET\n        path: /thing\n        read_only: true\n", 1)
	manifest = strings.Replace(manifest, "endpoints:\n", "endpoints:\n  api_base: "+s.provider.URL+"\n", 1)
	s.Require().NoError(s.store.ConnectorDefinitions.Seed(context.Background(), fstest.MapFS{s.builtinID + ".yaml": {Data: []byte(manifest)}}))
	id := s.connectionTo(s.builtinID)
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/connections/"+id+"/credentials", s.bearerToken(1, s.token), nil))
	s.validate(id)
	approving := map[string]string{}
	for _, tool := range s.tools(id).Tools {
		digest, err := mcp.ToolSchemaDigest(&mcpsdk.Tool{Name: tool.Name, Description: tool.Description, InputSchema: tool.InputSchema})
		s.Require().NoError(err)
		approving[tool.Name] = digest
	}
	s.Require().Contains(approving, "read_thing")
	s.pin(id, map[string]string{"echo": "pinned-before-it-changed", "read_thing": "pinned-by-an-older-router"})
	s.seedApproval(2, "", "    tools:\n      - name: echo\n        approved_digests: ["+approving["echo"]+"]\n"+
		"      - name: read_thing\n        approved_digests: ["+approving["read_thing"]+"]\n")

	validation := s.validate(id)

	s.Equal(validationNeedsReapproval, string(validation.Status))
	s.Equal([]string{"read_thing"}, validation.ChangedTools)
	s.Empty(toolchangestest.Held(s.builtinID), "an http tool is never counted, and echo is approved")
}

// seedApproval stores the given revision of the suite's built-in connector with a bearer scheme.
// It adds source to the MCP source and appends top to the manifest.
func (s *ConnectionToolsSuite) seedApproval(revision int, top, source string) {
	s.Require().NoError(s.store.ConnectorDefinitions.Seed(context.Background(), fstest.MapFS{s.builtinID + ".yaml": {
		Data: []byte(s.manifest(s.builtinID, revision, bearer.Name, source) + top)}}))
}
