//go:build integration

package api

import (
	"net/http"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/errcode"
	"github.com/GetStream/Vision-Agents/acceleration/internal/memory"
	"github.com/GetStream/Vision-Agents/acceleration/internal/permission"
)

// MemoriesSuite covers taking back what an agent remembers: by user, by session, and what
// ending a session leaves behind.
type MemoriesSuite struct {
	RouterSuite
}

func TestMemoriesSuite(t *testing.T) {
	runSuite(t, new(MemoriesSuite))
}

// ShadowMemoriesSuite reruns, with ROUTER_PERMISSIONS_MODE=shadow, the tests of MemoriesSuite in
// which enforce refuses a guest or an anonymous device first.
type ShadowMemoriesSuite struct{ MemoriesSuite }

func TestShadowMemoriesSuite(t *testing.T) {
	shadow := new(ShadowMemoriesSuite)
	shadow.permissionsMode = config.PermissionsShadow
	runSuite(t, shadow)
}

func (s *ShadowMemoriesSuite) BeforeTest(suiteName, testName string) {
	runsOnly(s.T(), testName, "TestADeviceListsNoOtherUsersMemories", "TestACallerNamingTheWildcardListsNoneOfItsSessionsMemories",
		"TestAUserListsTheirOwnMemories", "TestAUserListsOnlyTheirOwnMemoriesOfTheirSession", "TestAGuestsListsAreOnlyCounted")
	s.MemoriesSuite.BeforeTest(suiteName, testName)
}

func (s *MemoriesSuite) SetupTest() {
	s.useFixture("standard")
}

// answerToADeviceThatMayNotRead returns the status a guest or an anonymous device gets. In enforce it is 403, before
// the router checks whose memories the request names. In shadow it is the 400 from that check.
func (s *MemoriesSuite) answerToADeviceThatMayNotRead() int {
	if s.enforced() {
		return http.StatusForbidden
	}
	return http.StatusBadRequest
}

func (s *MemoriesSuite) TestTruncatingAUserForgetsOnlyThatUsersMemories() {
	theirs := s.remembered(s.utils.uuid())
	somebodyElses := s.remembered(s.utils.uuid())

	s.Equal(http.StatusNoContent, s.serverClient.do(
		http.MethodDelete, "/v1/agents/users/"+theirs.UserID+"/memories", nil, nil))

	s.False(s.isRemembered(theirs))
	s.True(s.isRemembered(somebodyElses), "another user's memories are kept")
}

func (s *MemoriesSuite) TestAnotherAppsSameUserIsNotForgotten() {
	// A user id is one app's own name for somebody, so two apps may use the same one.
	user := s.utils.uuid()
	mine := s.remembered(user)
	elsewhere := memory.Scope{AppID: s.utils.uuid(), UserID: user, RunID: s.utils.uuid()}
	s.remember(elsewhere)

	s.Equal(http.StatusNoContent, s.serverClient.do(
		http.MethodDelete, "/v1/agents/users/"+user+"/memories", nil, nil))

	s.False(s.isRemembered(mine))
	s.True(s.isRemembered(elsewhere))
}

func (s *MemoriesSuite) TestForgettingASessionKeepsTheUsersOtherMemories() {
	opened := s.client.createSession(textSession(nil))
	inTheSession := memory.Scope{AppID: s.customerID(), UserID: s.client.userID, RunID: opened.Id}
	earlier := memory.Scope{AppID: s.customerID(), UserID: s.client.userID, RunID: s.utils.uuid()}
	s.remember(inTheSession)
	s.remember(earlier)

	s.Equal(http.StatusNoContent, s.serverClient.do(
		http.MethodDelete, "/v1/agents/sessions/"+opened.Id+"/memories", nil, nil))

	s.False(s.isRemembered(inTheSession))
	s.True(s.isRemembered(earlier))
}

func (s *MemoriesSuite) TestAnotherAppsSessionMemoriesCannotBeForgotten() {
	opened := s.client.createSession(textSession(nil))
	learned := memory.Scope{AppID: s.customerID(), UserID: s.client.userID, RunID: opened.Id}
	s.remember(learned)

	s.assertHiddenFromOtherApps(func(as *testClient) int {
		return as.do(http.MethodDelete, "/v1/agents/sessions/"+opened.Id+"/memories", nil, nil)
	})

	s.True(s.isRemembered(learned), "a session id says nothing about whose it is")
}

func (s *MemoriesSuite) TestStoppingASessionKeepsWhatItRemembered() {
	// Memory is what the next conversation starts from, so stopping one is not forgetting
	// it.
	opened := s.client.createSession(textSession(nil))
	learned := memory.Scope{AppID: s.customerID(), UserID: s.client.userID, RunID: opened.Id}
	s.remember(learned)

	s.client.stopSession(opened.Id)

	s.True(s.isRemembered(learned))
}

func (s *MemoriesSuite) TestDeletingASessionForgetsOnlyWhatItRemembered() {
	remembering := textSession(nil)
	remembering.Memory = &SessionMemory{Enabled: true}
	opened := s.client.createSession(remembering)
	learned := memory.Scope{AppID: s.customerID(), UserID: s.client.userID, RunID: opened.Id}
	earlier := memory.Scope{AppID: s.customerID(), UserID: s.client.userID, RunID: s.utils.uuid()}
	s.remember(learned)
	s.remember(earlier)

	s.client.deleteSession(opened.Id)

	s.False(s.isRemembered(learned))
	s.True(s.isRemembered(earlier))
}

func (s *MemoriesSuite) TestOnlyTheAppsOwnBackendMayForgetAUser() {
	user := s.utils.uuid()

	s.assertPosture(serverOnly, func(as *testClient) int {
		return as.do(http.MethodDelete, "/v1/agents/users/"+user+"/memories", nil, nil)
	})
}

func (s *MemoriesSuite) TestADeleteSaysHowManyMemoriesItRemoved() {
	user := s.utils.uuid()
	s.remembered(user)
	s.remembered(user)
	opened := s.client.createSession(textSession(nil))
	s.remember(memory.Scope{AppID: s.customerID(), UserID: s.client.userID, RunID: opened.Id})

	s.Equal("2", s.deletedCount("/v1/agents/users/"+user+"/memories"))
	s.Equal("1", s.deletedCount("/v1/agents/sessions/"+opened.Id+"/memories"))
	s.Equal("0", s.deletedCount("/v1/agents/users/"+s.utils.uuid()+"/memories"), "a user nothing is known about")
}

// deletedCount deletes the memories at path as the app's backend, and is the count the 204
// carries.
func (s *MemoriesSuite) deletedCount(path string) string {
	response := s.serverClient.raw(http.MethodDelete, path, nil)
	defer response.Body.Close()
	s.Require().Equal(http.StatusNoContent, response.StatusCode, "an empty 204, as SDKs already released expect")
	return response.Header.Get("X-Deleted-Count")
}

func (s *MemoriesSuite) TestABackendListsWhatIsRememberedAboutAUser() {
	user := s.utils.uuid()
	first, second := s.remembered(user), s.remembered(user)
	s.remembered(s.utils.uuid())
	s.remember(memory.Scope{AppID: s.utils.uuid(), UserID: user, RunID: s.utils.uuid()})

	page := s.listed(s.serverClient, "/v1/agents/users/"+user+"/memories")

	s.Equal([]string{first.RunID, second.RunID}, sessionsOf(page), "the user's own, in this app only")
	for _, item := range page.Items {
		s.Equal(user, item.UserId)
	}
	s.False(page.HasMore)
}

func (s *MemoriesSuite) TestAUserListsTheirOwnMemories() {
	mine := s.remembered(s.client.userID)

	page := s.listed(s.client, "/v1/agents/users/"+s.client.userID+"/memories?limit=200")

	s.Contains(sessionsOf(page), mine.RunID)
	for _, item := range page.Items {
		s.Equal(s.client.userID, item.UserId)
	}
}

func (s *MemoriesSuite) TestADeviceListsNoOtherUsersMemories() {
	// Memories are kept by user id alone, so a guest going by a user's id would read the
	// user's: a guest's own are read by its backend.
	for _, device := range []*testClient{s.client, s.guestClient, s.anonymousClient} {
		want := http.StatusBadRequest
		if device.onTheGuestLine() {
			want = s.answerToADeviceThatMayNotRead()
		}
		other := s.remembered(s.utils.uuid())
		s.Equal(want, device.do(http.MethodGet, "/v1/agents/users/"+other.UserID+"/memories", nil, nil),
			"%s naming another user", device.kind)
	}
	s.Equal(s.answerToADeviceThatMayNotRead(), s.guestClient.do(http.MethodGet, "/v1/agents/users/"+s.guestClient.userID+"/memories", nil, nil),
		"a guest naming its own id")
}

func (s *MemoriesSuite) TestAUsersMemoriesArePagedThrough() {
	user := s.utils.uuid()
	for range 3 {
		s.remembered(user)
	}

	first := s.listed(s.serverClient, "/v1/agents/users/"+user+"/memories?limit=2")
	s.Require().True(first.HasMore)
	s.Require().NotNil(first.NextCursor)
	rest := s.listed(s.serverClient, "/v1/agents/users/"+user+"/memories?limit=2&cursor="+*first.NextCursor)

	s.Len(first.Items, 2)
	s.Len(rest.Items, 1)
	s.False(rest.HasMore)
	s.Nil(rest.NextCursor)
}

func (s *MemoriesSuite) TestACursorKeepsItsPageSize() {
	user := s.utils.uuid()
	for range 3 {
		s.remembered(user)
	}
	first := s.listed(s.serverClient, "/v1/agents/users/"+user+"/memories?limit=1")
	s.Require().NotNil(first.NextCursor)

	rest := s.listed(s.serverClient, "/v1/agents/users/"+user+"/memories?cursor="+*first.NextCursor)

	s.Len(rest.Items, 1, "the second page of one")
	s.Equal(http.StatusBadRequest, s.serverClient.do(http.MethodGet,
		"/v1/agents/users/"+user+"/memories?limit=2&cursor="+*first.NextCursor, nil, nil), "another size would skip memories")
}

func (s *MemoriesSuite) TestACursorOutsideTheListsPagesIsRefused() {
	user := s.utils.uuid()
	for _, position := range []memoryCursor{{Page: 0, Size: 50}, {Page: -1, Size: 50}, {Page: 2, Size: 0}, {Page: 2, Size: 201}} {
		s.Equal(http.StatusBadRequest, s.serverClient.do(http.MethodGet,
			"/v1/agents/users/"+user+"/memories?cursor="+*encodeCursor(position), nil, nil), "%+v", position)
	}
	s.Equal(http.StatusOK, s.serverClient.do(http.MethodGet,
		"/v1/agents/users/"+user+"/memories?cursor="+*encodeCursor(memoryCursor{Page: 2, Size: 200}), nil, nil))
}

func (s *MemoriesSuite) TestNoUserIdHoldingTheWildcardIsListedOrForgotten() {
	// The memory store reads "*" as any user, so it would list or delete every user's.
	kept := s.remembered(s.utils.uuid())
	for _, user := range []string{"*", "ali*", "%2A"} {
		s.Equal(http.StatusBadRequest, s.serverClient.do(http.MethodGet, "/v1/agents/users/"+user+"/memories", nil, nil), user)
		s.Equal(http.StatusBadRequest, s.serverClient.do(http.MethodDelete, "/v1/agents/users/"+user+"/memories", nil, nil), user)
	}

	s.True(s.isRemembered(kept))
}

func (s *MemoriesSuite) TestACallerNamingTheWildcardListsNoneOfItsSessionsMemories() {
	wild := s.data.claiming("*")
	opened := wild.createSession(textSession(nil))
	s.remember(memory.Scope{AppID: s.customerID(), UserID: s.utils.uuid(), RunID: opened.Id})

	s.Equal(s.answerToADeviceThatMayNotRead(), wild.do(http.MethodGet, "/v1/agents/sessions/"+opened.Id+"/memories", nil, nil))
}

// A guest has no session.memory, so in enforce it lists neither its own memories nor a session's.
// A router that gave the lists no row would refuse a signed-in user too.
func (s *MemoriesSuite) TestAGuestAndAnAnonymousDeviceAreRefusedBothLists() {
	if !s.enforced() {
		s.T().Skip("enforce only")
	}
	for _, device := range []*testClient{s.guestClient, s.anonymousClient} {
		s.refusedBothLists(device)
	}
}

// A guest the router minted holds a token of kind authenticated, which the handler lets list its own user's memories.
// Only the row for session.memory refuses it.
func (s *MemoriesSuite) TestAMintedGuestIsRefusedBothLists() {
	if !s.enforced() {
		s.T().Skip("enforce only")
	}
	s.refusedBothLists(s.mintedGuest())
}

func (s *MemoriesSuite) refusedBothLists(device *testClient) {
	opened := device.createSession(textSession(nil))
	for _, path := range []string{"/v1/agents/users/" + device.userID + "/memories", "/v1/agents/sessions/" + opened.Id + "/memories"} {
		status, code, message := s.refusedWith(device, http.MethodGet, path, nil)

		s.Equal(http.StatusForbidden, status, "%s %s", device.userID, path)
		s.Equal(errcode.PermissionDenied, code, "%s %s", device.userID, path)
		s.Contains(message, `"session.memory"`, "%s %s", device.userID, path)
	}
}

// Shadow counts the refusal that enforce would make and answers as before.
func (s *ShadowMemoriesSuite) TestAGuestsListsAreOnlyCounted() {
	byUser := permission.WouldRefuse.WithLabelValues(permission.CheckOperation, string(auth.KindGuest), "listUserMemories")
	bySession := permission.WouldRefuse.WithLabelValues(permission.CheckOperation, string(auth.KindGuest), "listSessionMemories")
	users, sessions := testutil.ToFloat64(byUser), testutil.ToFloat64(bySession)
	opened := s.guestClient.createSession(textSession(nil))

	s.Equal(http.StatusOK, s.guestClient.do(http.MethodGet, "/v1/agents/sessions/"+opened.Id+"/memories", nil, nil))
	s.Equal(http.StatusBadRequest, s.guestClient.do(http.MethodGet, "/v1/agents/users/"+s.utils.uuid()+"/memories", nil, nil))

	s.Equal(1.0, testutil.ToFloat64(byUser)-users)
	s.Equal(1.0, testutil.ToFloat64(bySession)-sessions)
}

func (s *MemoriesSuite) TestACursorTheListDidNotHandOutIsRefused() {
	s.Equal(http.StatusBadRequest, s.serverClient.do(http.MethodGet,
		"/v1/agents/users/"+s.utils.uuid()+"/memories?cursor=not-a-cursor", nil, nil))
}

func (s *MemoriesSuite) TestABackendListsWhatASessionLearned() {
	opened := s.client.createSession(textSession(nil))
	learned := memory.Scope{AppID: s.customerID(), UserID: s.client.userID, RunID: opened.Id}
	s.remember(learned)
	s.remembered(s.client.userID)

	page := s.listed(s.serverClient, "/v1/agents/sessions/"+opened.Id+"/memories")

	s.Equal([]string{opened.Id}, sessionsOf(page), "only what this session learned")
}

func (s *MemoriesSuite) TestAUserListsOnlyTheirOwnMemoriesOfTheirSession() {
	opened := s.client.createSession(textSession(nil))
	s.remember(memory.Scope{AppID: s.customerID(), UserID: s.client.userID, RunID: opened.Id})
	s.remember(memory.Scope{AppID: s.customerID(), UserID: s.utils.uuid(), RunID: opened.Id})

	page := s.listed(s.client, "/v1/agents/sessions/"+opened.Id+"/memories")

	s.Require().Len(page.Items, 1)
	s.Equal(s.client.userID, page.Items[0].UserId)
}

func (s *MemoriesSuite) TestAnotherUsersSessionMemoriesAreNotListed() {
	opened := s.client.createSession(textSession(nil))
	s.remember(memory.Scope{AppID: s.customerID(), UserID: s.client.userID, RunID: opened.Id})

	s.Equal(http.StatusNotFound, s.data.createUser().do(http.MethodGet, "/v1/agents/sessions/"+opened.Id+"/memories", nil, nil))
	s.assertHiddenFromOtherApps(func(as *testClient) int {
		return as.do(http.MethodGet, "/v1/agents/sessions/"+opened.Id+"/memories", nil, nil)
	})
}

// listed is the page of memories as reads path.
func (s *MemoriesSuite) listed(as *testClient, path string) MemoryPage {
	var page MemoryPage
	s.Require().Equal(http.StatusOK, as.do(http.MethodGet, path, nil, &page))
	return page
}

// sessionsOf is the session each listed memory was learned in, in the order listed.
func sessionsOf(page MemoryPage) []string {
	sessions := []string{}
	for _, item := range page.Items {
		sessions = append(sessions, value(item.SessionId))
	}
	return sessions
}

// remembered is a memory about a user of the suite's app, as one of its sessions would
// have left behind.
func (s *MemoriesSuite) remembered(user string) memory.Scope {
	scope := memory.Scope{AppID: s.customerID(), UserID: user, RunID: s.utils.uuid()}
	s.remember(scope)
	return scope
}

func (s *MemoriesSuite) remember(scope memory.Scope) {
	s.memories.mu.Lock()
	defer s.memories.mu.Unlock()
	s.memories.kept = append(s.memories.kept, scope)
}

func (s *MemoriesSuite) isRemembered(scope memory.Scope) bool {
	for _, kept := range s.memories.remaining() {
		if kept.AppID == scope.AppID && kept.UserID == scope.UserID && kept.RunID == scope.RunID {
			return true
		}
	}
	return false
}
