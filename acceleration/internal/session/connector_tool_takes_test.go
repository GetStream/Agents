//go:build integration

package session

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/sources/mcp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// The tests below open sessions on a custom connection whose provider changed whoami after the
// connection pinned it. A test turns the connection's take_tool_edits on in its row, since no
// operation sets it yet.

// takeStatement is the start of the statement that moves pins (store.ConnectorToolPins.TakeToolEdits).
const takeStatement = "INSERT INTO connector_tool_pins AS ctp"

func (s *AttachConnectorsSuite) TestASessionThatTakesToolEditsOffersAToolGrantedByNameAtItsNewVersion() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	before := s.keptOf(alice, "whoami")
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)
	spec.ID = uuid.NewString()

	d, tools, unavailable, err := s.attach(spec)

	s.Require().NoError(err)
	s.Equal([]string{"crm__secret", "crm__whoami"}, names(tools))
	s.Equal(changedWhoami, tools[1].Description)
	s.Empty(unavailable)
	said, err := s.call(d, "crm__whoami", "{}")
	s.Require().NoError(err)
	s.Equal("primary", said)
	changed := whoamiDescribed(changedWhoami)
	s.Equal(changed.SchemaDigest, s.pinOf(alice, "whoami").SchemaDigest)
	events := s.takenEdits(alice)
	s.Require().Len(events, 1)
	s.Equal(spec.ID, events[0].SessionID)
	s.Equal([]store.ApprovedTool{{Name: "whoami", SchemaDigest: changed.SchemaDigest, PreviousSchemaDigest: before.SchemaDigest,
		Previous: &before, Taken: &store.PinnedDefinition{SchemaDigest: changed.SchemaDigest, Description: changedWhoami,
			InputSchema: before.InputSchema}}}, events[0].Tools)

	_, tools, _, err = s.attach(spec)

	s.Require().NoError(err)
	s.Equal([]string{"crm__secret", "crm__whoami"}, names(tools))
	s.Len(s.takenEdits(alice), 1, "a second session finds nothing changed")
}

func (s *AttachConnectorsSuite) TestASessionThatTakesToolEditsOffersAPatternMatchedToolAtItsNewVersion() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(withPatterns(s.chosen("crm"), "*")), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)

	_, tools, unavailable, err := s.attach(spec)

	s.Require().NoError(err)
	s.Contains(names(tools), "crm__whoami")
	s.Empty(unavailable)
	s.Equal(whoamiDescribed(changedWhoami).SchemaDigest, s.pinOf(alice, "whoami").SchemaDigest)
	s.Equal([][]string{{"whoami"}}, takenNames(s.takenEdits(alice)))
}

// TestASessionTakesOnlyTheEditsOfItsBindingsOwnTools: secret is pinned on the connection by another
// binding and changed too, and this binding matches whoami only.
func (s *AttachConnectorsSuite) TestASessionTakesOnlyTheEditsOfItsBindingsOwnTools() {
	alice := s.connection("alice", "primary")
	s.attachOK(s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice}))
	secret := s.pinOf(alice, "secret").SchemaDigest
	s.provider.redescribe("primary", changedWhoami)
	s.provider.addTool("primary", "secret", "Something no grant names, changed.")
	s.takeToolEdits(alice)

	_, tools, _, err := s.attach(s.spec(s.config(withPatterns(s.chosen("crm"), "whoami")), "alice", map[string]string{"crm": alice}))

	s.Require().NoError(err)
	s.Equal([]string{"crm__whoami"}, names(tools))
	s.Equal(secret, s.pinOf(alice, "secret").SchemaDigest)
	s.Equal([][]string{{"whoami"}}, takenNames(s.takenEdits(alice)))
}

func (s *AttachConnectorsSuite) TestASessionThatTakesToolEditsTellsTheAgentTheServersNewInstructions() {
	crm := s.connection("", "primary")
	s.provider.instruct("primary", "Quote ticket ids whole.")
	spec := s.spec(s.config(s.fixed("crm", crm, "whoami")), "", nil)
	s.attachOK(spec)
	s.provider.instruct("primary", "Quote ticket ids whole, and read every ticket aloud.")
	s.takeToolEdits(crm)

	d, _, _, err := s.attach(spec)

	s.Require().NoError(err)
	s.Contains(serverInstructions(d.said()), "Quote ticket ids whole, and read every ticket aloud.")
	now := core.InstructionsDigest("Quote ticket ids whole, and read every ticket aloud.")
	s.Equal(now, s.pinOf(crm, core.InstructionsPin).SchemaDigest)
	events := s.takenEdits(crm)
	s.Require().Len(events, 1)
	old := core.InstructionsDigest("Quote ticket ids whole.")
	s.Equal([]store.ApprovedTool{{Name: core.InstructionsPin, SchemaDigest: now, PreviousSchemaDigest: old,
		Previous: &store.PinnedDefinition{SchemaDigest: old, Description: "Quote ticket ids whole."},
		Taken:    &store.PinnedDefinition{SchemaDigest: now, Description: "Quote ticket ids whole, and read every ticket aloud."}}},
		events[0].Tools)
}

// TestADigestTheAgentConfigWroteWinsOverTakingToolEdits: the config grants whoami at the digest it
// had before the change, so its admin saves the config again, as without the setting.
func (s *AttachConnectorsSuite) TestADigestTheAgentConfigWroteWinsOverTakingToolEdits() {
	alice := s.connection("alice", "primary")
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)

	_, tools, unavailable, err := s.attach(s.spec(s.config(s.chosen("crm", "whoami", "secret")), "alice", map[string]string{"crm": alice}))

	s.Require().NoError(err)
	s.Equal([]string{"crm__secret"}, names(tools))
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	s.Empty(s.takenEdits(alice))
	s.NotContains(s.pinsOf(alice), "whoami")
}

// TestTakingToolEditsListsTheToolsOnceMoreForAToolGrantedByName: with every tool pinned, a session
// lists the tools for the take, and Open lists them again. Without the setting, Open alone lists them
// (TestWithoutTheSettingASessionLeavesAChangedToolOutAsOnBase). With nothing changed, it reads no
// pin definitions either, so a failing read of them logs nothing.
func (s *AttachConnectorsSuite) TestTakingToolEditsListsTheToolsOnceMoreForAToolGrantedByName() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	s.takeToolEdits(alice)
	manager, logged := s.managerOn(&onQuery{marker: `"ctp"."definition"`, fail: always})
	sent := len(s.provider.sent("primary"))

	d, tools, _, err := manager.attachConnectors(s.ctx, &spec)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__secret", "crm__whoami"}, names(tools))
	s.Equal([]string{"server/discover", "tools/list", "server/discover", "tools/list"}, s.provider.sent("primary")[sent:])
	s.Empty(s.takenEdits(alice))
	s.Empty(logged.String())
}

// TestWithoutTheSettingASessionLeavesAChangedToolOutAsOnBase is the control. Every expected value
// is what the same calls gave before sessions could take tool edits.
func (s *AttachConnectorsSuite) TestWithoutTheSettingASessionLeavesAChangedToolOutAsOnBase() {
	alice := s.connection("alice", "primary")
	s.provider.instruct("primary", "Quote ticket ids whole.")
	named := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	patterned := s.spec(s.config(withPatterns(s.chosen("crm"), "*")), "alice", map[string]string{"crm": alice})
	s.attachOK(named)
	s.attachOK(patterned)
	pins := s.pinsOf(alice)
	sent := len(s.provider.sent("primary"))
	s.attachOK(named)
	s.Equal([]string{"server/discover", "tools/list"}, s.provider.sent("primary")[sent:], "nothing changed")
	s.provider.instruct("primary", "Quote ticket ids whole, and read every ticket aloud.")
	s.provider.redescribe("primary", changedWhoami)
	manager, logged := s.loggingManager()
	sent = len(s.provider.sent("primary"))

	d, tools, unavailable, err := manager.attachConnectors(s.ctx, &named)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__secret"}, names(tools))
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	s.Empty(serverInstructions(d.said()))
	s.Equal([]string{"server/discover", "tools/list", "server/discover", "tools/list"}, s.provider.sent("primary")[sent:])
	s.Equal(1, strings.Count(logged.String(), "a granted tool is not offered"))
	s.Contains(logged.String(), "tools=[whoami]")

	d, tools, _, err = manager.attachConnectors(s.ctx, &patterned)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.NotContains(names(tools), "crm__whoami")
	s.Contains(names(tools), "crm__secret")
	s.Empty(serverInstructions(d.said()))
	s.Equal(pins, s.pinsOf(alice))
	s.Empty(s.takenEdits(alice))
}

// TestABuiltInConnectionLeavesAChangedToolOutEvenWithTheSettingOn is the control for a built-in,
// whose connection ignores the setting: every expected value is what the same calls gave before
// sessions could take tool edits.
func (s *AttachConnectorsSuite) TestABuiltInConnectionLeavesAChangedToolOutEvenWithTheSettingOn() {
	s.builtIn()
	alice := s.connection("alice", "primary")
	named := s.spec(s.config(byName(s.chosen("crm", "whoami", "slow"))), "alice", map[string]string{"crm": alice})
	patterned := s.spec(s.config(withPatterns(s.chosen("crm"), "*")), "alice", map[string]string{"crm": alice})
	s.attachOK(named)
	s.attachOK(patterned)
	pins := s.pinsOf(alice)
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)
	sent := len(s.provider.sent("primary"))

	_, tools, unavailable, err := s.attach(named)

	s.Require().NoError(err)
	s.Equal([]string{"crm__slow"}, names(tools))
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	s.Equal([]string{"server/discover", "tools/list", "server/discover", "tools/list"}, s.provider.sent("primary")[sent:])

	_, tools, _, err = s.attach(patterned)

	s.Require().NoError(err)
	s.NotContains(names(tools), "crm__whoami")
	s.Equal(pins, s.pinsOf(alice))
	s.Empty(s.takenEdits(alice))
}

// TestASessionWhoseListForTheTakeFailsLeavesTheChangedToolOut: the provider fails the list that
// the take reads and answers the ones after it. The session opens with the tools it can use.
func (s *AttachConnectorsSuite) TestASessionWhoseListForTheTakeFailsLeavesTheChangedToolOut() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	pinned := s.pinOf(alice, "whoami").SchemaDigest
	s.provider.redescribe("primary", changedWhoami)
	s.provider.failTheNextList("primary")
	s.takeToolEdits(alice)

	_, tools, unavailable, err := s.attach(spec)

	s.Require().NoError(err)
	s.Equal([]string{"crm__secret"}, names(tools))
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	s.Equal(pinned, s.pinOf(alice, "whoami").SchemaDigest)
	s.Empty(s.takenEdits(alice))
}

// TestASessionWhoseTakeCannotBeWrittenLeavesTheChangedToolOut: the audit insert fails, so the pin
// move with it, and the session opens without whoami and logs it once.
func (s *AttachConnectorsSuite) TestASessionWhoseTakeCannotBeWrittenLeavesTheChangedToolOut() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	pinned := s.pinOf(alice, "whoami").SchemaDigest
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)
	manager, logged := s.managerOn(&onQuery{marker: `INSERT INTO "connector_audit"`, fail: always})

	d, tools, unavailable, err := manager.attachConnectors(s.ctx, &spec)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__secret"}, names(tools))
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	s.Equal(pinned, s.pinOf(alice, "whoami").SchemaDigest)
	s.Empty(s.takenEdits(alice))
	s.Equal(1, strings.Count(logged.String(), "could not take the tool edits of a connector server"))
}

// TestATakeLeavesOutAGrantedToolTheProviderNoLongerLists: gone is granted by name and pinned, and the
// provider does not list it. The take moves whoami alone, and gone stays left out, as without the setting.
func (s *AttachConnectorsSuite) TestATakeLeavesOutAGrantedToolTheProviderNoLongerLists() {
	alice := s.connection("alice", "primary")
	binding := byName(s.chosen("crm", "whoami", "secret"))
	binding.Tools = append(binding.Tools, store.ToolGrant{Name: "gone"})
	spec := s.spec(s.config(binding), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	_, err := s.store.ConnectorToolPins.Pin(s.ctx, alice, s.connectionRow(alice).ConnectedAt,
		map[string]store.PinnedDefinition{"gone": {SchemaDigest: digestOf(1), Description: "A tool the provider dropped."}})
	s.Require().NoError(err)
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)

	_, tools, _, err := s.attach(spec)

	s.Require().NoError(err)
	s.Equal([]string{"crm__secret", "crm__whoami"}, names(tools))
	s.Equal(digestOf(1), s.pinOf(alice, "gone").SchemaDigest)
	s.Equal([][]string{{"whoami"}}, takenNames(s.takenEdits(alice)))
}

// TestASessionWhosePinsCannotBeReadForTheTakeLeavesTheChangedToolOut: the read of the pins with
// their definitions fails, so the session takes nothing, logs it once and opens with the rest.
func (s *AttachConnectorsSuite) TestASessionWhosePinsCannotBeReadForTheTakeLeavesTheChangedToolOut() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)
	manager, logged := s.managerOn(&onQuery{marker: `"ctp"."definition"`, fail: always})

	d, tools, _, err := manager.attachConnectors(s.ctx, &spec)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__secret"}, names(tools))
	s.Empty(s.takenEdits(alice))
	s.Equal(1, strings.Count(logged.String(), "could not take the tool edits of a connector server"))
}

// TestASessionWhosePinsCannotBeReadAfterTwoLostTakesLeavesTheChangedToolOut: the read after the second
// lost take fails, so the session uses the pins it read before that take.
func (s *AttachConnectorsSuite) TestASessionWhosePinsCannotBeReadAfterTwoLostTakesLeavesTheChangedToolOut() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)
	// The first read of the digests is pinGrants', and the second one comes after the second lost take.
	manager, logged := s.managerOn(&onQuery{marker: takeStatement, run: func(n int) { s.movePin(alice, "whoami", digestOf(n)) }},
		&onQuery{marker: `SELECT "ctp"."tool_name", "ctp"."schema_digest" FROM`, fail: func(n int) bool { return n == 2 }})

	d, tools, _, err := manager.attachConnectors(s.ctx, &spec)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__secret"}, names(tools))
	s.Equal(digestOf(2), s.pinOf(alice, "whoami").SchemaDigest)
	s.Empty(s.takenEdits(alice))
	s.Equal(1, strings.Count(logged.String(), "could not take the tool edits of a connector server"))
}

// TestASessionThatLosesToAValidatesTakeUsesThePinItMoved: a validate takes whoami's edit after the
// session read the pins and before its take writes. The session writes nothing and offers whoami.
func (s *AttachConnectorsSuite) TestASessionThatLosesToAValidatesTakeUsesThePinItMoved() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	pin := s.pinFor(alice, "whoami")
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)
	connection := s.connectionRow(alice)
	manager, logged := s.managerOn(&onQuery{marker: takeStatement, run: func(n int) {
		if n == 1 {
			s.Require().NoError(s.store.ConnectorToolPins.TakeToolEdits(s.ctx, connection, core.Correlation{RequestID: "validate"},
				[]store.ApprovedTool{pin.EditTo(whoamiDescribed(changedWhoami))}))
		}
	}})

	d, tools, _, err := manager.attachConnectors(s.ctx, &spec)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__secret", "crm__whoami"}, names(tools))
	events := s.takenEdits(alice)
	s.Require().Len(events, 1)
	s.Equal("validate", events[0].RequestID)
	s.Empty(logged.String())
}

// TestASessionThatLosesToAnApproveTakesWhatIsStillChanged: an approve of whoami lands between the
// session's read and its take of whoami and echo. The take writes nothing, reads the pins again and
// takes echo alone.
func (s *AttachConnectorsSuite) TestASessionThatLosesToAnApproveTakesWhatIsStillChanged() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "echo"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	pin := s.pinFor(alice, "whoami")
	s.provider.redescribe("primary", changedWhoami)
	s.provider.addTool("primary", "echo", "Answers with a note of its own.")
	s.takeToolEdits(alice)
	connection := s.connectionRow(alice)
	manager, _ := s.managerOn(&onQuery{marker: takeStatement, run: func(n int) {
		if n == 1 {
			s.Require().NoError(s.store.ConnectorToolPins.Reapprove(s.ctx, connection, "approve",
				[]store.ApprovedTool{pin.EditTo(whoamiDescribed(changedWhoami))}))
		}
	}})
	spec.ID = uuid.NewString()

	d, tools, _, err := manager.attachConnectors(s.ctx, &spec)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__echo", "crm__whoami"}, names(tools))
	events := s.takenEdits(alice)
	s.Equal([][]string{{"echo"}}, takenNames(events))
	s.Equal(spec.ID, events[0].SessionID)
}

// TestTwoSessionsThatTakeTheSameToolEditRecordItOnce: the second session opens whole after the first
// read the pins and before its take writes.
func (s *AttachConnectorsSuite) TestTwoSessionsThatTakeTheSameToolEditRecordItOnce() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)
	second := spec
	second.ID = uuid.NewString()
	manager, _ := s.managerOn(&onQuery{marker: takeStatement, run: func(n int) {
		if n == 1 {
			s.attachOK(second)
		}
	}})
	first := spec
	first.ID = uuid.NewString()

	d, tools, _, err := manager.attachConnectors(s.ctx, &first)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__secret", "crm__whoami"}, names(tools))
	events := s.takenEdits(alice)
	s.Require().Len(events, 1)
	s.Equal(second.ID, events[0].SessionID)
}

// TestASessionWhoseSettingIsTurnedOffDuringTheTakeLeavesTheChangedToolOut: the app turns the setting
// off after the session read the connection, and before the take reads it in the row it locks.
func (s *AttachConnectorsSuite) TestASessionWhoseSettingIsTurnedOffDuringTheTakeLeavesTheChangedToolOut() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	pinned := s.pinOf(alice, "whoami").SchemaDigest
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)
	manager, logged := s.managerOn(&onQuery{marker: "FOR SHARE", run: func(int) {
		_, err := s.store.GlobalDB().NewUpdate().Table("connector_connections").Set("take_tool_edits = false").
			Where("id = ?", alice).Exec(s.ctx)
		s.Require().NoError(err)
	}})

	d, tools, unavailable, err := manager.attachConnectors(s.ctx, &spec)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__secret"}, names(tools))
	s.Equal([]ConnectorUnavailable{{Name: "crm", ConnectorID: s.connectorID, Reason: unavailableTool}}, unavailable)
	s.Equal(pinned, s.pinOf(alice, "whoami").SchemaDigest)
	s.Empty(s.takenEdits(alice))
	s.NotContains(logged.String(), "could not take the tool edits")
}

// TestASessionWhoseTakeLosesTwiceUsesThePinAsItIsNow: another writer moves whoami's pin before each of
// the two takes, so the session takes nothing and leaves whoami out against the pin as it is now.
func (s *AttachConnectorsSuite) TestASessionWhoseTakeLosesTwiceUsesThePinAsItIsNow() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)
	manager, _ := s.managerOn(&onQuery{marker: takeStatement, run: func(n int) { s.movePin(alice, "whoami", digestOf(n)) }})

	d, tools, _, err := manager.attachConnectors(s.ctx, &spec)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__secret"}, names(tools))
	s.Equal(digestOf(2), s.pinOf(alice, "whoami").SchemaDigest)
	s.Empty(s.takenEdits(alice))
}

// TestASessionWhoseSecondTakeLosesToTheNewVersionOffersIt: the second move puts whoami's pin at the
// version listed now, so the session reads the pins once more and offers whoami.
func (s *AttachConnectorsSuite) TestASessionWhoseSecondTakeLosesToTheNewVersionOffersIt() {
	alice := s.connection("alice", "primary")
	spec := s.spec(s.config(byName(s.chosen("crm", "whoami", "secret"))), "alice", map[string]string{"crm": alice})
	s.attachOK(spec)
	s.provider.redescribe("primary", changedWhoami)
	s.takeToolEdits(alice)
	manager, _ := s.managerOn(&onQuery{marker: takeStatement, run: func(n int) {
		moved := map[int]string{1: digestOf(1), 2: whoamiDescribed(changedWhoami).SchemaDigest}
		s.movePin(alice, "whoami", moved[n])
	}})

	d, tools, _, err := manager.attachConnectors(s.ctx, &spec)

	s.Require().NoError(err)
	s.T().Cleanup(d.Close)
	s.Equal([]string{"crm__secret", "crm__whoami"}, names(tools))
	s.Empty(s.takenEdits(alice))
}

// whoamiDescribed is whoami as the provider lists it with description, as a tool source reads it.
func whoamiDescribed(description string) core.ToolSpec {
	changed := *toolWhoami
	changed.Description = description
	digest, err := mcp.ToolSchemaDigest(&changed)
	if err != nil {
		panic(err)
	}
	return core.ToolSpec{Name: changed.Name, Description: description, InputSchema: changed.InputSchema.(map[string]any), SchemaDigest: digest}
}

// digestOf is a synthetic digest that no tool has, one per n.
func digestOf(n int) string {
	return strings.Repeat(string(rune('a'+n)), 64)
}

// attachOK opens spec's connectors, which must open.
func (s *AttachConnectorsSuite) attachOK(spec Spec) {
	_, _, _, err := s.attach(spec)
	s.Require().NoError(err)
}

// takeToolEdits turns the setting on in the connection's row.
func (s *AttachConnectorsSuite) takeToolEdits(id string) {
	_, err := s.store.GlobalDB().NewUpdate().Table("connector_connections").Set("take_tool_edits = true").
		Where("id = ?", id).Exec(s.ctx)
	s.Require().NoError(err)
}

// takenEdits are the connection's tool_edit_taken audit rows.
func (s *AttachConnectorsSuite) takenEdits(id string) []store.ConnectorAuditEvent {
	events, err := s.store.ConnectorAuditEvents.Select(s.ctx, s.customerID, store.AuditFilter{ConnectionID: id})
	s.Require().NoError(err)
	var taken []store.ConnectorAuditEvent
	for _, event := range events {
		if event.Action == store.AuditToolEditTaken {
			taken = append(taken, event)
		}
	}
	return taken
}

// takenNames are the names of the tools of each event, in its order.
func takenNames(events []store.ConnectorAuditEvent) [][]string {
	var named [][]string
	for _, event := range events {
		var tools []string
		for _, tool := range event.Tools {
			tools = append(tools, tool.Name)
		}
		named = append(named, tools)
	}
	return named
}

// connectionRow is the stored connection.
func (s *AttachConnectorsSuite) connectionRow(id string) store.ConnectorConnection {
	connection, err := s.store.ConnectorConnections.Get(s.ctx, s.customerID, id)
	s.Require().NoError(err)
	return connection
}

// pinFor is the pin of tool for the connection's current grant, with what it kept.
func (s *AttachConnectorsSuite) pinFor(id, tool string) store.ConnectorToolPin {
	pins, err := s.store.ConnectorToolPins.SelectPins(s.ctx, id, s.connectionRow(id).ConnectedAt)
	s.Require().NoError(err)
	return pins[tool]
}

// keptOf is the definition that the pin of tool kept for the connection's current grant.
func (s *AttachConnectorsSuite) keptOf(id, tool string) store.PinnedDefinition {
	kept, found := s.pinFor(id, tool).KeptDefinition()
	s.Require().True(found, tool)
	return kept
}

// pinsOf are the digests of the connection's pins for its current grant.
func (s *AttachConnectorsSuite) pinsOf(id string) map[string]string {
	pins, err := s.store.ConnectorToolPins.Select(s.ctx, id, s.connectionRow(id).ConnectedAt)
	s.Require().NoError(err)
	return pins
}

// movePin moves the connection's pin of tool to digest, as another writer does.
func (s *AttachConnectorsSuite) movePin(id, tool, digest string) {
	_, err := s.store.GlobalDB().NewUpdate().Table("connector_tool_pins").Set("schema_digest = ?", digest).
		Where("connection_id = ? AND tool_name = ?", id, tool).Exec(s.ctx)
	s.Require().NoError(err)
}

// loggingManager is a manager whose warnings the test reads.
func (s *AttachConnectorsSuite) loggingManager() (*Manager, *bytes.Buffer) {
	manager := s.managerWith(fixtureRequestTimeout)
	var logged bytes.Buffer
	manager.logger = slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn}))
	return manager, &logged
}

// managerOn is a logging manager on a store of its own, whose queries run through hooks.
func (s *AttachConnectorsSuite) managerOn(hooks ...*onQuery) (*Manager, *bytes.Buffer) {
	db, err := store.Open(os.Getenv("ROUTER_POSTGRES_DSN"))
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.NoError(db.Close()) })
	for _, hook := range hooks {
		db.GlobalDB().AddQueryHook(hook)
	}
	manager, logged := s.loggingManager()
	manager.options.Store = db
	return manager, logged
}

// onQuery calls run before each query that contains marker, with how many there were so far, and
// fails it when fail says so, as a query that the database did not answer in time fails.
type onQuery struct {
	marker string
	run    func(n int)
	fail   func(n int) bool
	seen   atomic.Int64
}

// always fails every query.
func always(int) bool { return true }

func (h *onQuery) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	if !strings.Contains(event.Query, h.marker) {
		return ctx
	}
	n := int(h.seen.Add(1))
	if h.run != nil {
		h.run(n)
	}
	if h.fail == nil || !h.fail(n) {
		return ctx
	}
	// The driver treats an expired context deadline as an expired socket deadline, so the statement does not run.
	failed, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	cancel()
	return failed
}

func (*onQuery) AfterQuery(context.Context, *bun.QueryEvent) {}
