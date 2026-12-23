//go:build integration

package api

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"

	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/bearer"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// baseToolsDigest is the tools_digest of the fake's two tools, as base c35a6468f answers it.
const baseToolsDigest = "32500f3fae086f0dc7a845b2474495444f39ba84bb098425255d4702422c6a84"

// TestAValidateShowsThePinnedAndTheListedVersionOfEachChangedTool: echo's pin kept the version it
// was pinned at. fail's pin was moved by a router of an earlier release, which writes only the
// digest, so its old definition no longer belongs to it and only its digest is shown.
func (s *ConnectionToolsSuite) TestAValidateShowsThePinnedAndTheListedVersionOfEachChangedTool() {
	id := s.connected(bearer.Name)
	s.validate(id)
	echo, fail := s.listedTool(id, "echo"), s.listedTool(id, "fail")
	oldSchema := map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}
	_, err := s.store.ConnectorToolPins.Pin(context.Background(), id, s.connectedAt(id), map[string]store.PinnedDefinition{
		"echo": {SchemaDigest: "pinned-echo", Description: "Repeats the text.", InputSchema: oldSchema},
		"fail": {SchemaDigest: "pinned-fail", Description: "Fails on purpose.", InputSchema: oldSchema},
	})
	s.Require().NoError(err)
	_, err = s.store.GlobalDB().NewUpdate().Table("connector_tool_pins").Set("schema_digest = ?", "moved-by-an-old-router").
		Where("connection_id = ? AND tool_name = ?", id, "fail").Exec(context.Background())
	s.Require().NoError(err)

	answer := s.validateAnswer(id)

	s.Equal([]any{
		map[string]any{"name": "echo",
			"pinned": map[string]any{"description": "Repeats the text.", "input_schema": oldSchema, "schema_digest": "pinned-echo"},
			"listed": map[string]any{"description": echo.Description, "input_schema": echo.InputSchema, "schema_digest": echo.SchemaDigest}},
		map[string]any{"name": "fail",
			"pinned": map[string]any{"schema_digest": "moved-by-an-old-router"},
			"listed": map[string]any{"description": fail.Description, "input_schema": fail.InputSchema, "schema_digest": fail.SchemaDigest}},
	}, answer["tool_changes"])
	s.NotContains(answer, "instructions_change")
	s.Equal([]any{"echo", "fail"}, answer["changed_tools"])
}

// TestAPinStoredBeforePinsKeptDefinitionsShowsOnlyItsDigest: a pin with no definition is one a
// router wrote before this release. An empty description is shown as kept, since a tool may have
// none.
func (s *ConnectionToolsSuite) TestAPinStoredBeforePinsKeptDefinitionsShowsOnlyItsDigest() {
	id := s.connected(bearer.Name)
	s.validate(id)
	s.pinKeepingNothing(id, map[string]string{"echo": "pinned-echo"})
	s.pin(id, map[string]string{"fail": "pinned-fail"})

	changes := s.validateAnswer(id)["tool_changes"].([]any)

	s.Require().Len(changes, 2)
	s.Equal(map[string]any{"schema_digest": "pinned-echo"}, changes[0].(map[string]any)["pinned"])
	s.Equal(map[string]any{"description": "", "schema_digest": "pinned-fail"}, changes[1].(map[string]any)["pinned"])
}

// TestAValidateShowsThePinnedAndTheListedInstructions: the instructions are not a tool, so they
// are not in tool_changes. A pin that kept no text shows only its digest.
func (s *ConnectionToolsSuite) TestAValidateShowsThePinnedAndTheListedInstructions() {
	s.provider.InstructMCP("Quote ticket ids whole.")
	s.T().Cleanup(func() { s.provider.InstructMCP("") })
	kept, lost := s.connected(bearer.Name), s.connected(bearer.Name)
	_, err := s.store.ConnectorToolPins.Pin(context.Background(), kept, s.connectedAt(kept), map[string]store.PinnedDefinition{
		core.InstructionsPin: {SchemaDigest: core.InstructionsDigest("Dates are UTC."), Description: "Dates are UTC."},
	})
	s.Require().NoError(err)
	s.pinKeepingNothing(lost, map[string]string{core.InstructionsPin: pinnedBefore})

	keptAnswer, lostAnswer := s.validateAnswer(kept), s.validateAnswer(lost)

	listed := map[string]any{"text": "Quote ticket ids whole.", "digest": core.InstructionsDigest("Quote ticket ids whole.")}
	s.Equal(map[string]any{"pinned": map[string]any{"text": "Dates are UTC.", "digest": core.InstructionsDigest("Dates are UTC.")},
		"listed": listed}, keptAnswer["instructions_change"])
	s.Equal(map[string]any{"pinned": map[string]any{"digest": pinnedBefore}, "listed": listed}, lostAnswer["instructions_change"])
	s.NotContains(keptAnswer, "tool_changes")
	s.Equal([]any{core.InstructionsPin}, keptAnswer["changed_tools"])
}

// TestEveryOtherValidateAnswerIsAsOnBase is the control: the expected bodies are those base
// c35a6468f answers (probe: the same three connections on base, 2026-12-23), with the connection
// id and the times taken out. A needs_reapproval answer only gains tool_changes or
// instructions_change.
func (s *ConnectionToolsSuite) TestEveryOtherValidateAnswerIsAsOnBase() {
	approved := s.builtInConnected()
	s.validate(approved)
	s.pin(approved, map[string]string{"echo": pinnedBefore})
	s.seedApproval(2, "", "    tools:\n      - name: echo\n        approved_digests: ["+s.listedDigests(approved)["echo"]+"]\n")
	changed := s.connected(bearer.Name)
	s.pin(changed, map[string]string{"echo": pinnedBefore, "fail": pinnedBefore})
	s.provider.InstructMCP("Quote ticket ids whole.")
	s.T().Cleanup(func() { s.provider.InstructMCP("") })
	said := s.connected(bearer.Name)
	s.pin(said, map[string]string{core.InstructionsPin: pinnedBefore})

	approvedAnswer, changedAnswer, saidAnswer := s.validateAnswer(approved), s.validateAnswer(changed), s.validateAnswer(said)

	s.Equal(map[string]any{"status": "connected", "tools_digest": baseToolsDigest}, approvedAnswer)
	s.Contains(changedAnswer, "tool_changes")
	delete(changedAnswer, "tool_changes")
	s.Equal(map[string]any{"changed_tools": []any{"echo", "fail"}, "code": "connector_tool_schema_changed",
		"error":  `the provider changed the pinned tools or instructions "echo", "fail": approve them with POST /v1/agents/connections/{id}/tools/approve`,
		"status": "needs_reapproval", "tools_digest": baseToolsDigest}, changedAnswer)
	s.Contains(saidAnswer, "instructions_change")
	delete(saidAnswer, "instructions_change")
	s.Equal(map[string]any{"changed_tools": []any{"(instructions)"}, "code": "connector_tool_schema_changed",
		"error":  `the provider changed the pinned tools or instructions "(instructions)": approve them with POST /v1/agents/connections/{id}/tools/approve`,
		"status": "needs_reapproval", "tools_digest": baseToolsDigest}, saidAnswer)
}

// TestAnApprovePinsTheVersionTheProviderListsNow: the next change of the tool or of the
// instructions shows what was approved as the pinned version.
func (s *ConnectionToolsSuite) TestAnApprovePinsTheVersionTheProviderListsNow() {
	s.provider.InstructMCP("Quote ticket ids whole.")
	s.T().Cleanup(func() { s.provider.InstructMCP("") })
	id := s.connected(bearer.Name)
	s.pin(id, map[string]string{"echo": pinnedBefore, core.InstructionsPin: pinnedBefore})
	s.validate(id)
	echo := s.listedTool(id, "echo")
	var tools ConnectionTools
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connections/"+id+"/tools", nil, &tools))
	s.Require().NotNil(tools.Instructions)
	approval := s.approval(id, "echo")
	approval["tools"] = append(approval["tools"].([]map[string]string),
		map[string]string{"name": core.InstructionsPin, "schema_digest": tools.Instructions.Digest})
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connections/"+id+"/tools/approve", approval, nil))

	pins, err := s.store.ConnectorToolPins.SelectPins(context.Background(), id, s.connectedAt(id))
	s.Require().NoError(err)
	echoPin, echoKept := pins["echo"].KeptDefinition()
	instructionsPin, instructionsKept := pins[core.InstructionsPin].KeptDefinition()

	s.True(echoKept)
	s.Equal(store.PinnedDefinition{SchemaDigest: echo.SchemaDigest, Description: echo.Description, InputSchema: echo.InputSchema}, echoPin)
	s.True(instructionsKept)
	s.Equal(store.PinnedDefinition{SchemaDigest: tools.Instructions.Digest, Description: "Quote ticket ids whole."}, instructionsPin)
}

// pinKeepingNothing pins the connection's tools at digests with no definition, as a router of an
// earlier release pins them.
func (s *ConnectionToolsSuite) pinKeepingNothing(id string, digests map[string]string) {
	s.pin(id, digests)
	_, err := s.store.GlobalDB().NewUpdate().Table("connector_tool_pins").Set("definition = NULL").
		Where("connection_id = ? AND tool_name IN (?)", id, bun.In(slices.Collect(maps.Keys(digests)))).Exec(context.Background())
	s.Require().NoError(err)
}

// validateAnswer is the body of a validate of id, decoded as a client reads it, with the
// connection id, the time and the duration taken out.
func (s *ConnectionToolsSuite) validateAnswer(id string) map[string]any {
	status, body := s.serverClient.call(http.MethodPost, "/v1/agents/connections/"+id+"/validate", nil)
	s.Require().Equal(http.StatusOK, status)
	var answer map[string]any
	s.Require().NoError(json.Unmarshal(body, &answer))
	s.Require().Equal(id, answer["connection_id"])
	delete(answer, "connection_id")
	delete(answer, "checked_at")
	delete(answer, "duration")
	return answer
}

// listedTool is the tool name of the connection's last validate, as GET .../tools shows it.
func (s *ConnectionToolsSuite) listedTool(id, name string) ConnectionTool {
	var tools ConnectionTools
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connections/"+id+"/tools", nil, &tools))
	index := slices.IndexFunc(tools.Tools, func(tool ConnectionTool) bool { return tool.Name == name })
	s.Require().GreaterOrEqual(index, 0, name)
	return tools.Tools[index]
}
