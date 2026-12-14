package sensitive

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/providers"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type SensitiveSuite struct {
	suite.Suite
	slack core.Manifest
}

func TestSensitiveSuite(t *testing.T) {
	suite.Run(t, new(SensitiveSuite))
}

// SetupTest reads the shipped slack.yaml, which lists the read tools of its MCP server in
// read_only_tools.
func (s *SensitiveSuite) SetupTest() {
	raw, err := fs.ReadFile(providers.FS, "slack.yaml")
	s.Require().NoError(err)
	s.slack, err = core.ParseManifest(raw)
	s.Require().NoError(err)
}

func patterns(list ...string) store.ConnectorBinding {
	return store.ConnectorBinding{Name: "chat", ConnectorID: "slack", ToolPatterns: &list}
}

// An agent.yaml synced by the CLI sends its tools: list as tool_patterns, so names of read
// tools arrive as patterns with no wildcard.
func (s *SensitiveSuite) TestPatternsThatNameOnlyReadOnlyToolsSendNothingOut() {
	unheld, sends := bindingSendsOut(patterns("slack_read_channel", "slack_search_public"), s.slack)

	s.False(sends)
	s.Empty(unheld)
}

func (s *SensitiveSuite) TestOfPatternsThatNameToolsOnlyTheWriteToolSendsOut() {
	unheld, sends := bindingSendsOut(patterns("slack_read_channel", "slack_send_message"), s.slack)

	s.True(sends)
	s.Equal([]string{"slack_send_message"}, unheld)
}

// A pattern with no wildcard is held as a tool granted by name is: by any require_approval
// entry that matches the name, one with ? included.
func (s *SensitiveSuite) TestAPatternThatNamesAWriteToolIsHeldByAnEntryThatMatchesTheName() {
	binding := patterns("slack_read_channel", "slack_send_message")
	binding.RequireApproval = []string{"slack_send_messag?"}

	unheld, sends := bindingSendsOut(binding, s.slack)

	s.False(sends)
	s.Empty(unheld)
}

// Control: the base 91d234f6e answered the same.
func (s *SensitiveSuite) TestAWildcardPatternOfReadOnlyToolsSendsOutAsBefore() {
	unheld, sends := bindingSendsOut(patterns("slack_read_*"), s.slack)

	s.True(sends)
	s.Equal([]string{"slack_read_*"}, unheld)
}

// path.Match reads *, ?, a class and an escape as wildcards, so a pattern with any of them is
// held only as a wildcard is. Each entry here matches the pattern's own text, as it would match
// a tool of that name, yet does not hold all the pattern matches. The base 91d234f6e answered
// the same.
func (s *SensitiveSuite) TestAPatternWithAnyWildcardIsHeldOnlyAsAWildcardIs() {
	for pattern, entry := range map[string]string{
		"slack_send_*":         "slack_send_?*",
		"slack_send_messag?":   "slack_send_messag?",
		"slack_send_messag[e]": "*",
		`slack_send\_message`:  "slack_send?_message",
	} {
		s.Run(pattern, func() {
			binding := patterns(pattern)
			binding.RequireApproval = []string{entry}

			unheld, sends := bindingSendsOut(binding, s.slack)

			s.True(sends)
			s.Equal([]string{pattern}, unheld)
		})
	}
}

// Control: the base 91d234f6e answered the same for tools granted by name.
func (s *SensitiveSuite) TestToolsGrantedByNameAreJudgedAsBefore() {
	binding := store.ConnectorBinding{Name: "chat", ConnectorID: "slack",
		Tools: []store.ToolGrant{{Name: "slack_read_channel"}, {Name: "slack_send_message"}}}

	unheld, sends := bindingSendsOut(binding, s.slack)

	s.True(sends)
	s.Equal([]string{"slack_send_message"}, unheld)
}

// A pattern pins no schema digest, so a session pins the http tool it names on first use,
// perhaps at a revision where the tool writes. It sends out as a grant by name with no digest.
func (s *SensitiveSuite) TestAPatternThatNamesAReadOnlyHTTPToolSendsOut() {
	api := core.Manifest{ID: "api", ToolSources: []core.SourceRule{{Kind: core.SourceKindHTTP,
		HTTPTools: []core.HTTPTool{{Name: "get_report", Method: "GET", Path: "/report", ReadOnly: true}}}}}

	unheld, sends := bindingSendsOut(patterns("get_report"), api)

	s.True(sends)
	s.Equal([]string{"get_report"}, unheld)
}
