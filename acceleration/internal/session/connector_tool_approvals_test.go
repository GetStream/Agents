//go:build integration

package session

import (
	"strings"
	"testing/fstest"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/sources/mcp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/toolchanges/toolchangestest"
)

// The tests below open a session on a built-in connector whose provider changed whoami after
// the connection pinned it. A later revision of the built-in approves whoami at a digest. The
// connection stays on revision 1.

// changedWhoami is whoami's description after the provider changed it.
const changedWhoami = "Says which account this is, and now something else too."

func (s *AttachConnectorsSuite) TestANamedGrantStreamApprovedAfterItsToolChangedIsOfferedAndNotCounted() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "slow"))), "alice", map[string]string{"crm": alice})
	_, _, _, err := s.attach(spec)
	s.Require().NoError(err)
	s.provider.redescribe("primary", changedWhoami)
	s.seedRevision(2, s.approving(changedWhoami), "")

	d, tools, unavailable, err := s.attach(spec)

	s.Require().NoError(err)
	s.Equal([]string{"crm__slow", "crm__whoami"}, names(tools))
	s.Empty(unavailable)
	s.Empty(toolchangestest.Held(s.connectorID))
	s.Equal(grants("whoami")[0].SchemaDigest, s.pinOf(alice, "whoami").SchemaDigest, "the pin stays as it is")
	answer, err := s.call(d, "crm__whoami", `{}`)
	s.Require().NoError(err)
	s.Equal("primary", answer)
}

func (s *AttachConnectorsSuite) TestAPatternMatchedToolStreamApprovedAfterItChangedIsOfferedAndNotCounted() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(withPatterns(s.chosen("crm"), "*")), "alice", map[string]string{"crm": alice})
	_, _, _, err := s.attach(spec)
	s.Require().NoError(err)
	s.provider.redescribe("primary", changedWhoami)
	s.seedRevision(2, s.approving(changedWhoami), "")

	_, tools, unavailable, err := s.attach(spec)

	s.Require().NoError(err)
	s.Contains(names(tools), "crm__whoami")
	s.Empty(unavailable)
	s.Empty(toolchangestest.Held(s.connectorID))
	s.Equal(grants("whoami")[0].SchemaDigest, s.pinOf(alice, "whoami").SchemaDigest, "the pin stays as it is")
}

// TestAnApprovalOfAnotherSchemaLeavesTheChangedToolOutAndCountsIt: Stream approved a schema the
// provider does not list, so the session leaves whoami out and counts it, as with no approval.
func (s *AttachConnectorsSuite) TestAnApprovalOfAnotherSchemaLeavesTheChangedToolOutAndCountsIt() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	named := s.spec(s.config(byName(s.chosen("crm", "whoami", "slow"))), "alice", map[string]string{"crm": alice})
	patterned := s.spec(s.config(withPatterns(s.chosen("crm"), "*")), "alice", map[string]string{"crm": alice})
	for _, spec := range []Spec{named, patterned} {
		_, _, _, err := s.attach(spec)
		s.Require().NoError(err)
	}
	s.provider.redescribe("primary", changedWhoami)
	s.seedRevision(2, s.approving("Says which account this is, and a third thing."), "")

	for _, spec := range []Spec{named, patterned} {
		_, tools, unavailable, err := s.attach(spec)
		s.Require().NoError(err)
		s.NotContains(names(tools), "crm__whoami")
		s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	}

	s.Equal(map[string]map[string]any{s.connectorID + "/whoami": {"value": 2.0, "increase": 2.0}}, toolchangestest.Held(s.connectorID))
}

// TestAnApprovalDoesNotUnlockADigestTheAgentConfigWrote: the config grants whoami at the digest
// it had before the change, so the admin who wrote it saves the config again.
func (s *AttachConnectorsSuite) TestAnApprovalDoesNotUnlockADigestTheAgentConfigWrote() {
	s.builtIn()
	fixed := s.fixed("crm", s.connection("", "primary"), "whoami", "slow")
	chosen := s.chosen("crm", "whoami", "slow")
	alice := s.connection("alice", "primary")
	s.provider.redescribe("primary", changedWhoami)
	s.seedRevision(2, s.approving(changedWhoami), "")

	for _, spec := range []Spec{s.spec(s.config(fixed), "", nil), s.spec(s.config(chosen), "alice", map[string]string{"crm": alice})} {
		_, tools, unavailable, err := s.attach(spec)
		s.Require().NoError(err)
		s.Equal([]string{"crm__slow"}, names(tools))
		s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	}
}

// TestAnApprovalWithdrawnByALaterRevisionLeavesTheToolOutAgain: revision 3 drops the approved
// digest, and the session reads the latest revision.
func (s *AttachConnectorsSuite) TestAnApprovalWithdrawnByALaterRevisionLeavesTheToolOutAgain() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "slow"))), "alice", map[string]string{"crm": alice})
	_, _, _, err := s.attach(spec)
	s.Require().NoError(err)
	s.provider.redescribe("primary", changedWhoami)
	s.seedRevision(2, s.approving(changedWhoami), "")
	_, tools, _, err := s.attach(spec)
	s.Require().NoError(err)
	s.Require().Contains(names(tools), "crm__whoami")
	s.seedRevision(3, "", "")

	_, tools, unavailable, err := s.attach(spec)

	s.Require().NoError(err)
	s.Equal([]string{"crm__slow"}, names(tools))
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	s.Equal(map[string]map[string]any{s.connectorID + "/whoami": {"value": 1.0, "increase": 1.0}}, toolchangestest.Held(s.connectorID))
}

// TestAnApprovalMasksTheConnectionsCapturedValue: the provider writes the connection's user_id
// into whoami's description, so Stream approved the digest with {metadata.user_id} in its place.
// The approval fits Alice's connection, whose description holds her id.
func (s *AttachConnectorsSuite) TestAnApprovalMasksTheConnectionsCapturedValue() {
	const capture = "capture:\n  - name: user_id\n    from: token_response\n    path: $.user_id\n"
	s.seedBuiltIn(func(id string, revision int) string {
		return strings.Replace(s.crmManifest(id, revision), "{account}", "primary", 1) + capture
	})
	alice := s.connection("alice", "primary")
	s.setState(alice, func(state *core.CredentialState) { state.Metadata = map[string]string{"user_id": "U0ALICE"} })
	named := s.spec(s.config(byName(s.chosen("crm", "slow", "whoami"))), "alice", map[string]string{"crm": alice})
	patterned := s.spec(s.config(withPatterns(s.chosen("crm"), "slow", "whoami")), "alice", map[string]string{"crm": alice})
	for _, spec := range []Spec{named, patterned} {
		_, _, _, err := s.attach(spec)
		s.Require().NoError(err)
	}
	s.provider.redescribe("primary", "Says which account this is. Your user_id is U0ALICE.")
	s.seedRevision(2, "    masked_captures: [user_id]\n"+s.approving("Says which account this is. Your user_id is {metadata.user_id}."), capture)

	for _, spec := range []Spec{named, patterned} {
		_, tools, unavailable, err := s.attach(spec)
		s.Require().NoError(err)
		s.Equal([]string{"crm__slow", "crm__whoami"}, names(tools))
		s.Empty(unavailable)
	}
}

// TestAnApprovalDoesNotOfferAToolThatHasNoPin: the list that pinGrants reads leaves whoami out
// and the list that Open reads has it, at the digest Stream approved. Without a pin the session
// leaves whoami out, as on base, and the next session pins it and offers it.
func (s *AttachConnectorsSuite) TestAnApprovalDoesNotOfferAToolThatHasNoPin() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	s.seedRevision(2, s.approving(toolWhoami.Description), "")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "slow"))), "alice", map[string]string{"crm": alice})
	s.provider.hideFromTheNextList("primary", "whoami")

	_, tools, unavailable, err := s.attach(spec)

	s.Require().NoError(err)
	s.Equal([]string{"crm__slow"}, names(tools))
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	var pinned int
	s.Require().NoError(s.store.GlobalDB().NewSelect().Table("connector_tool_pins").ColumnExpr("count(*)").
		Where("connection_id = ?", alice).Where("tool_name = ?", "whoami").Scan(s.ctx, &pinned))
	s.Zero(pinned, "the session pinned a tool that its list did not hold")

	_, tools, unavailable, err = s.attach(spec)

	s.Require().NoError(err)
	s.Equal([]string{"crm__slow", "crm__whoami"}, names(tools))
	s.Empty(unavailable)
}

// approving is the tool rule that approves whoami as listed with description.
func (s *AttachConnectorsSuite) approving(description string) string {
	changed := *toolWhoami
	changed.Description = description
	digest, err := mcp.ToolSchemaDigest(&changed)
	s.Require().NoError(err)
	return "    tools:\n      - name: whoami\n        approved_digests: [" + digest + "]\n"
}

// seedRevision seeds revision of the test's built-in, with source added to its MCP source and
// top after it.
func (s *AttachConnectorsSuite) seedRevision(revision int, source, top string) {
	manifest := strings.Replace(s.crmManifest(s.connectorID, revision), "{account}", "primary", 1) + source + top
	s.Require().NoError(s.store.ConnectorDefinitions.Seed(s.ctx, fstest.MapFS{s.connectorID + ".yaml": {Data: []byte(manifest)}}))
}
