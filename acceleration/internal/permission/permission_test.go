package permission

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

type PermissionSuite struct {
	suite.Suite
	guestNames []Name
}

func TestPermissionSuite(t *testing.T) {
	suite.Run(t, new(PermissionSuite))
}

func (s *PermissionSuite) SetupTest() {
	s.guestNames = []Name{SessionCreate, SessionRead, SessionList, SessionStop, TurnCreate}
}

func (s *PermissionSuite) TestServerAndAuthenticatedCanDoEverything() {
	for _, kind := range []auth.Kind{auth.KindServer, auth.KindAuthenticated} {
		set := For(kind, routing.Caller{})
		for _, name := range All {
			s.True(set.Can(name), "%s %s", kind, name)
		}
	}
}

// A permission added later but missing from All must still reach the signed-in kinds, and only them.
func (s *PermissionSuite) TestSignedInKindsHaveAPermissionAllDoesNotList() {
	unlisted := Name("image.create")
	s.True(For(auth.KindServer, routing.Caller{}).Can(unlisted))
	s.True(For(auth.KindAuthenticated, routing.Caller{}).Can(unlisted))
	s.False(For(auth.KindGuest, routing.Caller{}).Can(unlisted))
	s.False(For(auth.KindAnonymous, routing.Caller{}).Can(unlisted))
	s.False(For(auth.KindAuthenticated, routing.Caller{Guest: true}).Can(unlisted), "a minted guest")
}

func (s *PermissionSuite) TestGuestAndAnonymousCanDoExactlyTheGuestFive() {
	for _, kind := range []auth.Kind{auth.KindGuest, auth.KindAnonymous} {
		set := For(kind, routing.Caller{})
		for _, name := range All {
			s.Equal(s.contains(s.guestNames, name), set.Can(name), "%s %s", kind, name)
		}
		s.False(set.Can(SessionVoice))
	}
}

func (s *PermissionSuite) TestAnUnknownKindCanDoNothing() {
	set := For(auth.Kind("robot"), routing.Caller{})
	s.Empty(set.CallerKind(), "a kind the map does not have is no label of its own")
	for _, name := range All {
		s.False(set.Can(name), string(name))
	}
}

func (s *PermissionSuite) TestForReadsServerSideAsTheBackend() {
	s.True(For(auth.KindGuest, routing.Caller{ServerSide: true}).Can(SessionVoice))
}

func (s *PermissionSuite) TestForReadsARouterMintedGuestAsAGuest() {
	set := For(auth.KindAuthenticated, routing.Caller{Guest: true})
	s.False(set.Can(SessionVoice))
	s.True(set.Can(TurnCreate))
	s.Equal(auth.KindGuest, set.CallerKind())
}

func (s *PermissionSuite) TestMissingNamesOnlyWhatIsMissing() {
	need := []Name{TurnCreate, SessionVoice, SearchRun}
	s.Equal([]Name{SessionVoice, SearchRun}, For(auth.KindGuest, routing.Caller{}).Missing(need))
	s.Nil(For(auth.KindAuthenticated, routing.Caller{}).Missing(need))
}

func (s *PermissionSuite) TestDeniedErrorNamesEachPermissionAndWhatToDo() {
	err := &DeniedError{Kind: auth.KindGuest, Missing: []Name{SessionVoice, SearchRun}}
	s.Equal(`a guest cannot use "session.voice", "search.run": sign the user in, or send the request from your server`,
		err.Error())
}

func (s *PermissionSuite) TestDeniedErrorNamesAnAnonymousUserAndAnUnknownKind() {
	s.Equal(`an anonymous user cannot use "search.run": sign the user in, or send the request from your server`,
		(&DeniedError{Kind: auth.KindAnonymous, Missing: []Name{SearchRun}}).Error())
	s.Equal(`this user cannot use "search.run": sign the user in, or send the request from your server`,
		(&DeniedError{Missing: []Name{SearchRun}}).Error())
}

func (s *PermissionSuite) TestOperationsOpenToEveryDeviceNeedNothing() {
	for _, id := range []string{"createGuestUser", "getPrices"} {
		need, ok := Operations[id]
		s.True(ok, id)
		s.NotNil(need, id)
		s.Empty(need, id)
	}
}

func (s *PermissionSuite) TestEveryOperationNeedsOnlyKnownPermissions() {
	for id, need := range Operations {
		for _, name := range need {
			s.True(s.contains(All, name), "%s needs unknown %s", id, name)
		}
	}
	require.Len(s.T(), Operations, 34)
	for id, need := range Variants {
		for _, name := range need {
			s.True(s.contains(All, name), "%s needs unknown %s", id, name)
		}
	}
}

// The posture test reads the map it checks, so only this table catches a row of Operations that
// gives a device more, or less, than the design says.
func (s *PermissionSuite) TestEachOperationNeedsTheDesignsPermissions() {
	design := map[string][]Name{
		"createSession": {SessionCreate}, "openSocketSession": {SessionCreate, SessionVoice},
		"forkSession": {SessionCreate, SessionRead}, "resumeSession": {SessionRead, TurnCreate},
		"getSession": {SessionRead}, "watchSession": {SessionRead}, "querySessions": {SessionList},
		"updateSession": {SessionUpdate}, "stopSession": {SessionStop}, "deleteSession": {SessionDelete},
		"startSessionVoice": {SessionUpdate, SessionVoice}, "stopSessionVoice": {SessionUpdate},
		"addSessionTools": {SessionTools}, "removeSessionTool": {SessionTools},
		"answerConversationToolApproval": {ToolApprove}, "createResponse": {TurnCreate},
		"activateResponse": {TurnRewrite}, "rewindSession": {TurnRewrite},
		"listResponses": {SessionRead}, "getResponseBranch": {SessionRead},
		"listResponseSiblings": {SessionRead}, "listResponseItems": {SessionRead},
		"listUserMemories": {SessionMemory}, "listSessionMemories": {SessionMemory},
		"listScheduledTasks": {TaskRead}, "getScheduledTask": {TaskRead}, "listScheduledTaskRuns": {TaskRead},
		"updateScheduledTask": {TaskManage}, "deleteScheduledTask": {TaskManage},
		"pauseScheduledTask": {TaskManage}, "resumeScheduledTask": {TaskManage},
		"createGuestUser": {}, "getPrices": {}, "search": {SearchRun},
	}
	s.Len(Operations, len(design))
	for id, want := range design {
		s.ElementsMatch(want, Operations[id], id)
	}
	s.Equal(map[string][]Name{ReplaceResponse: {TurnRewrite}, ResponseVideos: {SessionVideo}, ResponseAudio: {SessionVoice}}, Variants)
}

func (s *PermissionSuite) contains(names []Name, name Name) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}
