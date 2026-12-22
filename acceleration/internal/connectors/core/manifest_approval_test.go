package core

import "strings"

// approvedDigest and otherDigest are SHA-256 digests in lowercase hex that no test tool has.
const (
	approvedDigest = "a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1"
	otherDigest    = "b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2"
)

// approving is a manifest that captures user_id and team_id, masks both and approves send at
// approvedDigest and otherDigest.
func approving() []byte {
	return minimal("endpoints:\n  mcp: https://mcp.example.com/mcp\nscopes:\n  list: [chat:write]\n" +
		"capture:\n  - name: user_id\n    from: token_response\n    path: $.user_id\n" +
		"  - name: team_id\n    from: token_response\n    path: $.team.id\n" +
		"tool_sources:\n  - kind: mcp\n    endpoint: mcp\n    masked_captures: [user_id, team_id]\n    tools:\n" +
		"      - name: send\n        approved_digests: [" + approvedDigest + ", " + otherDigest + "]\n")
}

// A revision that only adds approved digests or masked captures reads as the one before, since
// sessions and validates read both from the latest revision. Defect caught: a connection shown
// outdated after an approval.
func (s *ManifestSuite) TestARevisionThatOnlyApprovesDigestsOrMasksAValueReadsAsTheOneBefore() {
	pinned := s.revisedFrom("    read_only_tools:", "    tools:\n      - name: run_select\n        needs_scopes: [read]\n    read_only_tools:")
	later := s.revisedFrom("    read_only_tools:", "    tools:\n      - name: run_select\n        needs_scopes: [read]\n"+
		"        approved_digests: ["+approvedDigest+"]\n      - name: list_tables\n        approved_digests: ["+otherDigest+"]\n"+
		"    read_only_tools:")
	later.ToolSources[0].MaskedCaptures = []string{"user_id"}
	s.Require().NotEqual(pinned, later)

	s.True(pinned.ReadsAsConnection(later))
	s.True(later.ReadsAsConnection(pinned))
	s.True(s.pinned().ReadsAsConnection(s.revisedFrom("    read_only_tools:",
		"    tools:\n      - name: run_select\n        approved_digests: ["+approvedDigest+"]\n    read_only_tools:")))
}

// The scopes of a tool still count beside its approved digests. Defect caught: a rule dropped
// whole because it approves a digest.
func (s *ManifestSuite) TestARevisionChangingTheScopesOfAToolWithApprovedDigestsReadsOtherwise() {
	pinned := s.revisedFrom("    read_only_tools:", "    tools:\n      - name: run_select\n        needs_scopes: [read]\n"+
		"        approved_digests: ["+approvedDigest+"]\n    read_only_tools:")
	later := s.revisedFrom("    read_only_tools:", "    tools:\n      - name: run_select\n        needs_scopes: [read, write]\n"+
		"        approved_digests: ["+approvedDigest+"]\n    read_only_tools:")

	s.False(pinned.ReadsAsConnection(later))
}

func (s *ManifestSuite) TestAToolWithApprovedDigestsNeedsNoScope() {
	_, err := ParseManifest(approving())
	s.NoError(err)
}

func (s *ManifestSuite) TestAToolWithNeitherScopesNorApprovedDigestsIsRejected() {
	_, err := ParseManifest(toolSource("      - name: send\n"))
	s.ErrorContains(err, `tool_sources[0].tools[0].needs_scopes: is required when approved_digests is empty: a tool that needs no scope is left out`)
}

func (s *ManifestSuite) TestAnApprovedDigestThatIsNotLowercaseHexSHA256IsRejected() {
	for _, digest := range []string{strings.ToUpper(approvedDigest), approvedDigest[1:], approvedDigest + "1", "sha256:" + approvedDigest[7:]} {
		_, err := ParseManifest(toolSource("      - name: send\n        approved_digests: [\"" + digest + "\"]\n"))
		s.ErrorContains(err, `tool_sources[0].tools[0].approved_digests[0]: "`+digest+`" is not a SHA-256 in lowercase hex`, digest)
	}
}

func (s *ManifestSuite) TestAnApprovedDigestNamedTwiceIsRejected() {
	_, err := ParseManifest(toolSource("      - name: send\n        approved_digests: [" + approvedDigest + ", " + otherDigest + ", " + approvedDigest + "]\n"))
	s.ErrorContains(err, `tool_sources[0].tools[0].approved_digests[2]: "`+approvedDigest+`" is named twice`)
}

func (s *ManifestSuite) TestAMaskedCaptureTheManifestDoesNotCaptureIsRejected() {
	raw := strings.Replace(string(approving()), "masked_captures: [user_id, team_id]", "masked_captures: [user_id, enterprise_id]", 1)
	_, err := ParseManifest([]byte(raw))
	s.ErrorContains(err, `tool_sources[0].masked_captures[1]: "enterprise_id" is not a capture of the manifest`)
}

func (s *ManifestSuite) TestAMaskedCaptureNamedTwiceIsRejected() {
	raw := strings.Replace(string(approving()), "masked_captures: [user_id, team_id]", "masked_captures: [team_id, user_id, team_id]", 1)
	_, err := ParseManifest([]byte(raw))
	s.ErrorContains(err, `tool_sources[0].masked_captures[2]: "team_id" is named twice`)
}

// The approval of a tool is its approved digests, and each masked capture the connection has
// a value for, with the placeholder that replaces it.
func (s *ManifestSuite) TestAnApprovalHoldsTheDigestsAndAMaskForEachCapturedValue() {
	m, err := ParseManifest(approving())
	s.Require().NoError(err)

	s.Equal(ToolApproval{Digests: []string{approvedDigest, otherDigest},
		Masks: []string{"U0ALICE", "{metadata.user_id}", "T0ACME", "{metadata.team_id}"}},
		m.Approval("send", map[string]string{"user_id": "U0ALICE", "team_id": "T0ACME", "enterprise_id": "E0ACME"}))
}

// Defect caught: an empty value masked, which strings.NewReplacer would write between every two
// characters of the description.
func (s *ManifestSuite) TestACapturedValueThatIsEmptyOrMissingIsNotMasked() {
	m, err := ParseManifest(approving())
	s.Require().NoError(err)

	s.Equal(ToolApproval{Digests: []string{approvedDigest, otherDigest}, Masks: []string{"T0ACME", "{metadata.team_id}"}},
		m.Approval("send", map[string]string{"user_id": "", "team_id": "T0ACME"}))
	s.Equal(ToolApproval{Digests: []string{approvedDigest, otherDigest}}, m.Approval("send", nil))
}

func (s *ManifestSuite) TestAToolTheManifestDoesNotNameHasNoApproval() {
	m, err := ParseManifest(approving())
	s.Require().NoError(err)

	s.Equal(ToolApproval{Masks: []string{"U0ALICE", "{metadata.user_id}"}}, m.Approval("search", map[string]string{"user_id": "U0ALICE"}),
		"no digests, and the masks the source has, so a log can say what to approve")
	s.Zero(Manifest{}.Approval("send", map[string]string{"user_id": "U0ALICE"}))
}

// beside is a manifest whose mcp source has rule among its tools and whose http source writes the
// tool postit.
func beside(rule string) []byte {
	return minimal("endpoints:\n  mcp: https://mcp.example.com/mcp\n  http: https://api.example.com/api\n" +
		"scopes:\n  list: [chat:write]\ntool_sources:\n  - kind: mcp\n    endpoint: mcp\n    tools:\n" + rule +
		"  - kind: http\n    endpoint: http\n    http_tools:\n      - name: postit\n        description: Posts a note.\n" +
		"        method: GET\n        path: /postit\n        read_only: true\n")
}

// An http tool's digest holds its method and path, which the digest of an mcp tool does not, so
// no approval fits it. Defect caught: an approval of an mcp tool offering the http tool of the
// same name.
func (s *ManifestSuite) TestAnApprovedDigestOnAToolOfAnHTTPSourceIsRejected() {
	_, err := ParseManifest(beside("      - name: send\n        approved_digests: [" + approvedDigest + "]\n" +
		"      - name: postit\n        approved_digests: [" + approvedDigest + "]\n"))

	s.ErrorContains(err, `tool_sources[0].tools[1].approved_digests: must be empty: "postit" is a tool of tool_sources[1], an http source, and only a tool of an mcp source can be approved`)
	s.NotContains(err.Error(), `tools[0]`, "send is not an http tool")
}

// The refusal is about the approval alone: a rule that gives the http tool's name scopes keeps
// working as it did.
func (s *ManifestSuite) TestAToolRuleThatNamesAnHTTPToolAndApprovesNothingIsAccepted() {
	_, err := ParseManifest(beside("      - name: postit\n        needs_scopes: [chat:write]\n"))

	s.NoError(err)
}
