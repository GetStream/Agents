//go:build integration

package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation/chattest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// SessionDeleteSuite covers deleting a session, which takes it away rather than stopping it.
type SessionDeleteSuite struct {
	RouterSuite
}

func TestSessionDeleteSuite(t *testing.T) {
	runSuite(t, new(SessionDeleteSuite))
}

func (s *SessionDeleteSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *SessionDeleteSuite) TestADeletedRunningSessionIsGone() {
	opened := s.client.createSession(textSession(nil))

	s.client.deleteSession(opened.Id)

	s.assertDoesNotReach(s.client, opened.Id)
	s.NotContains(ids(s.client.querySessions(SessionQuery{}).Items), opened.Id)
}

func (s *SessionDeleteSuite) TestAStoppedSessionCanStillBeDeleted() {
	opened := s.client.createSession(textSession(nil))
	s.client.stopSession(opened.Id)
	s.Require().Contains(ids(s.client.querySessions(SessionQuery{}).Items), opened.Id)

	s.client.deleteSession(opened.Id)

	s.NotContains(ids(s.client.querySessions(SessionQuery{}).Items), opened.Id)
}

func (s *SessionDeleteSuite) TestADeletedSessionCannotBeDeletedTwice() {
	opened := s.client.createSession(textSession(nil))
	s.client.deleteSession(opened.Id)

	s.Equal(http.StatusNotFound, s.client.do(http.MethodDelete, "/v1/agents/sessions/"+opened.Id, nil, nil))
}

func (s *SessionDeleteSuite) TestAnotherUserCannotDeleteASession() {
	opened := s.client.createSession(textSession(nil))
	s.client.stopSession(opened.Id)

	s.Equal(http.StatusNotFound,
		s.data.createUser().do(http.MethodDelete, "/v1/agents/sessions/"+opened.Id, nil, nil))
	s.Contains(ids(s.client.querySessions(SessionQuery{}).Items), opened.Id)
}

func (s *SessionDeleteSuite) TestAnotherAppCannotDeleteASession() {
	opened := s.client.createSession(textSession(nil))

	s.assertHiddenFromOtherApps(func(as *testClient) int {
		return as.do(http.MethodDelete, "/v1/agents/sessions/"+opened.Id, nil, nil)
	})
	s.assertReaches(s.client, opened.Id)
}

func (s *SessionDeleteSuite) TestTheAppsBackendMayDeleteAUsersSession() {
	opened := s.client.createSession(textSession(nil))

	s.serverClient.deleteSession(opened.Id)

	s.assertDoesNotReach(s.client, opened.Id)
}

// conversationOf opens a text session as client and checks the router made the session's own
// channel, agent:<session id>, so a test that finds it gone afterwards is not passing on a
// channel that never was.
func (s *SessionDeleteSuite) conversationOf(client *testClient, request CreateSessionRequest) Session {
	opened := client.createSession(request)
	s.Require().Equal("agent:"+opened.Id, value(opened.ConversationId))
	_, made := s.chat.Channel(opened.Id)
	s.Require().True(made, "the router made no channel for the session")
	return opened
}

func (s *SessionDeleteSuite) TestDeletingAUsersSessionDeletesTheChannelMadeForIt() {
	opened := s.conversationOf(s.client, textSession(nil))

	s.client.deleteSession(opened.Id)

	_, kept := s.chat.Channel(opened.Id)
	s.False(kept, "the transcript outlived its session")
}

func (s *SessionDeleteSuite) TestDeletingASessionOpenedForNoUserDeletesTheChannelMadeForIt() {
	// A test started from the command line opens a session for no user and deletes it when it
	// ends; its channel was left behind, where no API could list or delete it.
	custom := map[string]any{"origin": "playground", "test": map[string]any{"started_from": "cli"}}
	opened := s.conversationOf(s.serverClient, CreateSessionRequest{Custom: &custom})

	s.serverClient.deleteSession(opened.Id)

	_, kept := s.chat.Channel(opened.Id)
	s.False(kept, "the transcript outlived its session")
	s.assertDoesNotReach(s.serverClient, opened.Id)
}

func (s *SessionDeleteSuite) TestAChannelAnotherSessionCarriedOnIsKept() {
	first := s.conversationOf(s.serverClient, textSession(nil))
	s.serverClient.stopSession(first.Id)
	second := s.serverClient.createSession(CreateSessionRequest{LegacyConversationId: pointerTo("agent:" + first.Id)})
	s.Require().Equal("agent:"+first.Id, value(second.ConversationId))
	s.serverClient.stopSession(second.Id)

	s.serverClient.deleteSession(first.Id)

	_, kept := s.chat.Channel(first.Id)
	s.True(kept, "the conversation another session holds was deleted")
}

func (s *SessionDeleteSuite) TestASessionNeverDeletesAChannelItWasOpenedOnByName() {
	// The session that made the channel is deleted first, so no other session holds it when the
	// one opened on it by name is deleted.
	first := s.conversationOf(s.serverClient, textSession(nil))
	s.serverClient.stopSession(first.Id)
	second := s.serverClient.createSession(CreateSessionRequest{LegacyConversationId: pointerTo("agent:" + first.Id)})
	s.serverClient.stopSession(second.Id)
	s.serverClient.deleteSession(first.Id)

	s.serverClient.deleteSession(second.Id)

	_, kept := s.chat.Channel(first.Id)
	s.True(kept, "a session deleted the channel it was opened on")
}

func (s *SessionDeleteSuite) TestTheChannelOfAForkedSessionIsKept() {
	// A fork reopened later reads the history it carries from its parent's channel.
	parent := s.conversationOf(s.client, textSession(nil))
	s.client.forkSession(parent.Id, ForkSessionRequest{})

	s.client.deleteSession(parent.Id)

	_, kept := s.chat.Channel(parent.Id)
	s.True(kept, "the channel a fork reads was deleted")
}

func (s *SessionDeleteSuite) TestAChannelAChannelLineCarriesOnIsKept() {
	opened := s.conversationOf(s.serverClient, textSession(nil))
	s.Require().NoError(s.store.ContactMapEntries.Upsert(context.Background(), &store.ContactMapEntry{
		CustomerID: s.customerID(), ConfigID: s.utils.uuid(), Kind: "sms",
		Address: "+1555" + s.utils.uuid()[:7], ConversationID: "agent:" + opened.Id,
	}))

	s.serverClient.deleteSession(opened.Id)

	_, kept := s.chat.Channel(opened.Id)
	s.True(kept, "the conversation the next SMS opens was deleted")
}

func (s *SessionDeleteSuite) TestASessionNamedAfterAnAgentKeepsThatAgentsCallChannel() {
	// Every call of the agent writes its transcript into agent:<agent id>, and a backend may open
	// a session given the agent's id as its own on that channel.
	agent := s.utils.uuid()
	s.chat.PutChannel(agent, map[string]any{conversation.CustomerField: s.customerID()})
	opened := s.serverClient.createSession(CreateSessionRequest{Id: &agent, LegacyConversationId: pointerTo("agent:" + agent)})
	s.Require().Equal("agent:"+agent, value(opened.ConversationId))

	s.serverClient.deleteSession(opened.Id)

	_, kept := s.chat.Channel(agent)
	s.True(kept, "the agent's call transcripts were deleted")
}

func (s *SessionDeleteSuite) TestAChatFailureKeepsTheSessionToDeleteAgain() {
	opened := s.conversationOf(s.client, textSession(nil))
	s.chat.Fail(http.MethodDelete, "/channels/agent/"+opened.Id)

	status, body := s.client.call(http.MethodDelete, "/v1/agents/sessions/"+opened.Id, nil)

	s.Require().Equal(http.StatusServiceUnavailable, status)
	answer := answered(s.T(), body)
	s.Equal("unavailable", answer.Code)
	s.Equal("the router could not delete the Stream Chat transcript of the session now, so it did not delete the session: "+
		"try again later", answer.Message)
	s.NotContains(string(body), "boom")
	s.assertReaches(s.client, opened.Id)
	_, kept := s.chat.Channel(opened.Id)
	s.Require().True(kept)

	s.chat.Heal(http.MethodDelete, "/channels/agent/"+opened.Id)
	s.client.deleteSession(opened.Id)

	_, kept = s.chat.Channel(opened.Id)
	s.False(kept, "the transcript outlived its session")
	s.assertDoesNotReach(s.client, opened.Id)
}

func (s *SessionDeleteSuite) TestAChannelChatRefusesTheRouterToDeleteDoesNotKeepTheSession() {
	// A credential Chat refuses the delete is refused it every time, so the session could never
	// be deleted.
	opened := s.conversationOf(s.client, textSession(nil))
	s.chat.FailWith(http.MethodDelete, "/channels/agent/"+opened.Id, http.StatusForbidden)

	s.client.deleteSession(opened.Id)

	s.assertDoesNotReach(s.client, opened.Id)
}

func (s *SessionDeleteSuite) TestAChannelChatNoLongerHasDoesNotKeepTheSession() {
	// A delete sent again after Chat deleted the channel but the answer was lost finds no channel.
	opened := s.conversationOf(s.client, textSession(nil))
	s.chat.RefuseWith(http.MethodDelete, "/channels/agent/"+opened.Id,
		chattest.Refusal{Status: http.StatusNotFound, Code: 16, Message: "channel not found"})

	s.client.deleteSession(opened.Id)

	s.assertDoesNotReach(s.client, opened.Id)
}

// SessionDeleteWithoutMemorySuite is a deployment with no memory provider, whose deletes
// have no memory store to wait on.
type SessionDeleteWithoutMemorySuite struct {
	RouterSuite
}

func TestSessionDeleteWithoutMemorySuite(t *testing.T) {
	runSuite(t, new(SessionDeleteWithoutMemorySuite))
}

func (s *SessionDeleteWithoutMemorySuite) SetupSuite() {
	s.memoryOff = true
	s.RouterSuite.SetupSuite()
}

func (s *SessionDeleteWithoutMemorySuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *SessionDeleteWithoutMemorySuite) TestASessionIsDeletedWithNoMemoryStore() {
	s.Require().Equal(http.StatusBadRequest, s.serverClient.do(
		http.MethodDelete, "/v1/agents/users/"+s.utils.uuid()+"/memories", nil, nil), "the deployment has no memory")
	opened := s.client.createSession(textSession(nil))

	s.Equal(http.StatusNoContent, s.client.do(http.MethodDelete, "/v1/agents/sessions/"+opened.Id, nil, nil))
	s.assertDoesNotReach(s.client, opened.Id)
}
