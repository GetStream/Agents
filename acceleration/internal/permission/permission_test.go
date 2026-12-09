package permission

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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

// The names come from the source, not from All, so a constant that someone forgets to add to All shows up here.
func (s *PermissionSuite) TestAllListsEveryDeclaredName() {
	declared := s.declaredNames()
	s.NotEmpty(declared)
	for _, name := range declared {
		s.True(s.contains(All, name), "%s is declared but missing from All, so the server loses it: add it to All", name)
	}
	s.Len(All, len(declared), "All lists a permission twice or one no constant declares, or two constants share a value")
}

// notGranted lists, for each caller kind, the permissions it does not have. A new permission must be granted to the
// kind or listed here, so adding one forces a decision for users and guests, not only for the server.
var notGranted = map[auth.Kind][]Name{
	auth.KindServer:        {},
	auth.KindAuthenticated: {},
	auth.KindGuest:         notGrantedToGuests,
	auth.KindAnonymous:     notGrantedToGuests,
}

var notGrantedToGuests = []Name{
	SessionUpdate, SessionDelete, SessionVoice, SessionVideo, SessionMemory, SessionIncognito, SessionNavigate,
	SessionConnectors, SessionTools, ToolApprove, TurnRewrite, TaskRead, TaskManage, SearchRun, SandboxRun,
	ImageGenerate, AgentDelegate,
}

// Every kind must grant each permission or list it as not granted, so a new permission reaches no kind by default.
func (s *PermissionSuite) TestEveryKindHasADecisionForEveryPermission() {
	s.ElementsMatch(slices.Collect(maps.Keys(permissionsByCallerKind)), slices.Collect(maps.Keys(notGranted)),
		"every caller kind needs an entry in notGranted, and an entry for a kind that is gone is stale")
	declared := s.declaredNames()
	for kind := range permissionsByCallerKind {
		set := For(kind, routing.Caller{})
		for _, name := range declared {
			listed := s.contains(notGranted[kind], name)
			s.False(set.Can(name) && listed, "%s is granted to %s and also listed as not granted: remove it from notGranted", name, kind)
			s.True(set.Can(name) || listed, "%s has no decision for %s: grant it in permissions.go, or add it to notGranted", name, kind)
		}
	}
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

// declaredNames returns the value of every constant of type Name in the package's source files.
func (s *PermissionSuite) declaredNames() []Name {
	files, err := filepath.Glob("*.go")
	s.Require().NoError(err)
	var declared []Name
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		s.Require().NoError(err)
		for _, decl := range parsed.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value := spec.(*ast.ValueSpec)
				if typ, ok := value.Type.(*ast.Ident); !ok || typ.Name != "Name" {
					continue
				}
				for _, expr := range value.Values {
					literal, ok := expr.(*ast.BasicLit)
					s.Require().True(ok && literal.Kind == token.STRING, "%s: write a Name constant as a string literal", file)
					text, err := strconv.Unquote(literal.Value)
					s.Require().NoError(err)
					declared = append(declared, Name(text))
				}
			}
		}
	}
	return declared
}

func (s *PermissionSuite) contains(names []Name, name Name) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}
