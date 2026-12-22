//go:build integration

package session

import (
	"context"
	"strings"
	"testing/fstest"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/toolchanges/toolchangestest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// The tests below open a session on a built-in connector whose provider changed whoami, and
// read what the changed-tool alert holds for that connector. The session itself offers what it
// offers on base: the tests beside them in this suite pin that for a custom connector.

// TestEachNamedGrantWhoseToolChangedSinceItsPinIsCounted: the provider changed whoami and secret
// since the session pinned them, so each is its own alert, once.
func (s *AttachConnectorsSuite) TestEachNamedGrantWhoseToolChangedSinceItsPinIsCounted() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret", "slow"))), "alice", map[string]string{"crm": alice})
	_, _, _, err := s.attach(spec)
	s.Require().NoError(err)
	s.provider.redescribe("primary", "Says which account this is, and now something else too.")
	s.provider.addTool("primary", "secret", "Reads the secret, and now something else too.")

	_, tools, unavailable, err := s.attach(spec)

	s.Require().NoError(err)
	s.Equal([]string{"crm__slow"}, names(tools))
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	s.Equal(map[string]map[string]any{
		s.connectorID + "/whoami": {"value": 1.0, "increase": 1.0},
		s.connectorID + "/secret": {"value": 1.0, "increase": 1.0},
	}, toolchangestest.Held(s.connectorID))
}

func (s *AttachConnectorsSuite) TestAPatternMatchedToolChangedSinceItsPinIsCounted() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(withPatterns(s.chosen("crm"), "*")), "alice", map[string]string{"crm": alice})
	_, _, _, err := s.attach(spec)
	s.Require().NoError(err)
	s.provider.redescribe("primary", "Says which account this is, and now something else too.")

	_, tools, unavailable, err := s.attach(spec)

	s.Require().NoError(err)
	s.NotContains(names(tools), "crm__whoami")
	s.Contains(names(tools), "crm__secret")
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	s.Equal(map[string]map[string]any{s.connectorID + "/whoami": {"value": 1.0, "increase": 1.0}}, toolchangestest.Held(s.connectorID))
}

// TestOnlyAPinCountsAToolAConfigGrantsAtADigest: the config wrote secret's digest as 64 zeros,
// which the provider never listed, and whoami's as the one it listed before it changed whoami.
// The app writes a config, so neither is counted. A session that pinned whoami counts its change.
func (s *AttachConnectorsSuite) TestOnlyAPinCountsAToolAConfigGrantsAtADigest() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	pinned := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	_, _, _, err := s.attach(pinned)
	s.Require().NoError(err)
	fixed := s.fixed("crm", s.connection("", "primary"), "secret", "whoami", "slow")
	fixed.Tools[0].SchemaDigest = staleDigest
	s.provider.redescribe("primary", "Says which account this is, and now something else too.")

	_, tools, unavailable, err := s.attach(s.spec(s.config(fixed), "", nil))

	s.Require().NoError(err)
	s.Equal([]string{"crm__slow"}, names(tools))
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	s.Empty(toolchangestest.Held(s.connectorID))
	_, _, _, err = s.attach(pinned)
	s.Require().NoError(err)
	s.Equal(map[string]map[string]any{s.connectorID + "/whoami": {"value": 1.0, "increase": 1.0}}, toolchangestest.Held(s.connectorID))
}

// TestAChangedToolOfACustomConnectorIsNotCounted: the app's own server names its tools, so a
// change there is the app's to review and adds no series.
func (s *AttachConnectorsSuite) TestAChangedToolOfACustomConnectorIsNotCounted() {
	alice := s.connection("alice", "primary")
	named := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	patterned := s.spec(s.config(withPatterns(s.chosen("crm"), "*")), "alice", map[string]string{"crm": alice})
	stale := s.fixed("crm", s.connection("", "primary"), "secret", "whoami")
	stale.Tools[1].SchemaDigest = staleDigest
	for _, spec := range []Spec{named, patterned} {
		_, _, _, err := s.attach(spec)
		s.Require().NoError(err)
	}
	s.provider.redescribe("primary", "Says which account this is, and now something else too.")

	for _, spec := range []Spec{named, patterned, s.spec(s.config(stale), "", nil)} {
		_, tools, _, err := s.attach(spec)
		s.Require().NoError(err)
		s.NotContains(names(tools), "crm__whoami", "the tool changed, so the session leaves it out")
	}

	s.Empty(toolchangestest.Held(s.connectorID))
}

// TestAChangedToolOfABuiltInWhoseServerTheConnectionPicksIsNotCounted: the connection's input
// names the server, so the app could make it list any tools it likes.
func (s *AttachConnectorsSuite) TestAChangedToolOfABuiltInWhoseServerTheConnectionPicksIsNotCounted() {
	s.builtInAtItsInput()
	alice := s.connection("alice", "primary")
	named := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	patterned := s.spec(s.config(withPatterns(s.chosen("crm"), "*")), "alice", map[string]string{"crm": alice})
	for _, spec := range []Spec{named, patterned} {
		_, _, _, err := s.attach(spec)
		s.Require().NoError(err)
	}
	s.provider.redescribe("primary", "Says which account this is, and now something else too.")

	for _, spec := range []Spec{named, patterned} {
		_, tools, unavailable, err := s.attach(spec)
		s.Require().NoError(err)
		s.NotContains(names(tools), "crm__whoami", "the tool changed, so the session leaves it out")
		s.Contains(names(tools), "crm__secret")
		s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	}

	s.Empty(toolchangestest.Held(s.connectorID))
}

// TestAGrantedToolTheProviderDoesNotListIsNotCounted: the session pinned whoami, and then the
// provider dropped it, so there is no change to review.
func (s *AttachConnectorsSuite) TestAGrantedToolTheProviderDoesNotListIsNotCounted() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	_, _, _, err := s.attach(spec)
	s.Require().NoError(err)
	s.provider.servers["primary"].RemoveTools("whoami")

	_, tools, _, err := s.attach(spec)

	s.Require().NoError(err)
	s.Equal([]string{"crm__secret"}, names(tools))
	s.Empty(toolchangestest.Held(s.connectorID))
}

// TestAToolLeftOutWithItsSchemaUnchangedIsNotCounted: a fixed binding that grants whoami by name
// alone never pins it. A session pins broken, but broken's schema does not compile. So the
// session offers neither. The provider lists both at the digest they always had, so neither is
// counted.
func (s *AttachConnectorsSuite) TestAToolLeftOutWithItsSchemaUnchangedIsNotCounted() {
	s.builtIn()
	broken := &mcpsdk.Tool{Name: "broken", Description: "Takes a schema of another host.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"note": map[string]any{"$ref": "https://schemas.example.com/note.json"}}}}
	s.provider.servers["primary"].AddTool(broken, func(context.Context, *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		return &mcpsdk.CallToolResult{}, nil
	})
	byNameOnly := byName(s.fixed("crm", s.connection("", "primary"), "whoami", "secret"))
	byNameOnly.Tools[1].SchemaDigest = grants("secret")[0].SchemaDigest
	uncompiled := s.chosen("crm", "secret")
	uncompiled.Tools = append(uncompiled.Tools, store.ToolGrant{Name: "broken"})
	alice := map[string]string{"crm": s.connection("alice", "primary")}

	for _, spec := range []Spec{s.spec(s.config(byNameOnly), "", nil), s.spec(s.config(byName(uncompiled)), "alice", alice)} {
		_, tools, unavailable, err := s.attach(spec)
		s.Require().NoError(err)
		s.Equal([]string{"crm__secret"}, names(tools))
		s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	}

	s.Empty(toolchangestest.Held(s.connectorID))
}

func (s *AttachConnectorsSuite) TestABuiltInWhoseToolsAllMatchCountsNothing() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret")), withPatterns(s.chosen("all"), "*")), "alice",
		map[string]string{"crm": alice, "all": alice})

	for range 2 {
		_, tools, unavailable, err := s.attach(spec)
		s.Require().NoError(err)
		s.Subset(names(tools), []string{"crm__whoami", "crm__secret", "all__whoami", "all__secret"})
		s.Empty(unavailable)
	}

	s.Empty(toolchangestest.Held(s.connectorID))
}

// builtIn makes the test's connector a built-in with an id of its own, since the counter of
// changed tools is the process's and every other test counts into it too. Its MCP endpoint is
// the primary account's, written out in full.
func (s *AttachConnectorsSuite) builtIn() {
	s.seedBuiltIn(func(id string, revision int) string {
		return strings.Replace(s.crmManifest(id, revision), "{account}", "primary", 1)
	})
}

// builtInAtItsInput is builtIn with the MCP endpoint at the path the connection's account input
// names, so the connection picks the server.
func (s *AttachConnectorsSuite) builtInAtItsInput() {
	s.seedBuiltIn(s.crmManifest)
}

// seedBuiltIn seeds the built-in that manifest gives the YAML of.
func (s *AttachConnectorsSuite) seedBuiltIn(manifest func(id string, revision int) string) {
	s.connectorID, s.revision = toolchangestest.NewConnectorID(), 1
	s.Require().NoError(s.store.ConnectorDefinitions.Seed(s.ctx, fstest.MapFS{s.connectorID + ".yaml": {
		Data: []byte(manifest(s.connectorID, s.revision))}}))
	id := s.connectorID
	s.T().Cleanup(func() {
		_, err := s.store.GlobalDB().ExecContext(context.Background(),
			"DELETE FROM connector_definitions WHERE customer_id = ? AND id = ?", store.BuiltinCustomer, id)
		s.NoError(err)
	})
}
