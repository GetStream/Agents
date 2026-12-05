//go:build integration

package api

import (
	"context"
	"strings"
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// ThreadConversationSuite covers which session is held on a thread channel. A device's agent id is refused before this
// is asked, since only a backend may send agent_id, so its half is not reached over HTTP.
type ThreadConversationSuite struct {
	RouterSuite

	channel string
	cid     string
	device  context.Context
	backend context.Context
}

func TestThreadConversationSuite(t *testing.T) {
	runSuite(t, new(ThreadConversationSuite))
}

func (s *ThreadConversationSuite) SetupTest() {
	s.useApp(s.data.createApp())
	s.channel = conversation.ThreadChannelPrefix + s.utils.uuid()
	s.cid = "agent:" + s.channel
	s.device = s.T().Context()
	s.backend = reqctx.WithServerSide(s.device, true)
	_, err := s.store.ChannelThreads.Link(s.device, &store.ChannelThread{
		ChannelID: s.channel, CustomerID: s.customerID(), ConnectorID: "slack", ProviderUnitID: "T1",
		ThreadKey: "C1:" + s.utils.uuid(), ConnectionID: "connection-" + s.utils.uuid(), ThreadParts: map[string]string{},
	})
	s.Require().NoError(err)
}

// asked is a text session that keeps its conversation, under the thread channel's agent id.
func (s *ThreadConversationSuite) asked() session.Spec {
	return session.Spec{AgentID: s.channel, Text: true, PersistConversation: true}
}

// leftAsItIs checks that spec is not held on a thread channel, and that its ctx is not told of one.
func (s *ThreadConversationSuite) leftAsItIs(ctx context.Context, customerID string, spec session.Spec) {
	s.T().Helper()
	left := spec
	s.Equal(ctx, s.router.threadConversation(ctx, customerID, &left))
	s.Equal(spec, left)
}

// Without the id taken away, Spec.Normalize would refuse a resumed conversation that also names an agent.
func (s *ThreadConversationSuite) TestABackendsTextSessionIsHeldOnItsThreadChannel() {
	spec := s.asked()

	ctx := s.router.threadConversation(s.backend, s.customerID(), &spec)

	s.Equal(conversation.RouterOpensThread(s.backend, s.cid), ctx)
	s.Equal(session.Spec{Text: true, PersistConversation: true, ConversationID: s.cid, Thread: true}, spec)
}

// A customer who guessed the channel of another would read what is said there.
func (s *ThreadConversationSuite) TestAnotherCustomersThreadChannelIsAnyOtherAgentID() {
	s.leftAsItIs(s.backend, "another-customer", s.asked())
	s.leftAsItIs(s.device, "another-customer", s.asked())
}

// The people in the thread are not the device's to write as, whatever case it spells the channel in.
func (s *ThreadConversationSuite) TestADeviceIsBarredFromTheThreadChannelItNames() {
	for _, id := range []string{s.channel, strings.ToUpper(s.channel), " " + s.channel} {
		spec := s.asked()
		spec.AgentID = id
		asked := spec

		ctx := s.router.threadConversation(s.device, s.customerID(), &spec)

		s.True(conversation.Barred(ctx, "agent:"+id), id)
		s.Equal(asked, spec, id)
	}
}

// A call or an incognito session would otherwise write in the thread, and a channel of another spelling would be
// opened in place of the thread's own.
func (s *ThreadConversationSuite) TestABackendsOtherSessionsAreLeftAsTheyAre() {
	call, unkept, upper := s.asked(), s.asked(), s.asked()
	call.Text = false
	unkept.PersistConversation = false
	upper.AgentID = strings.ToUpper(s.channel)

	s.leftAsItIs(s.backend, s.customerID(), call)
	s.leftAsItIs(s.backend, s.customerID(), unkept)
	s.leftAsItIs(s.backend, s.customerID(), upper)
}

// An id no thread channel has is an ordinary agent id, for a device too.
func (s *ThreadConversationSuite) TestAnIDNoThreadChannelHasIsLeftAsItIs() {
	spec := s.asked()
	spec.AgentID = conversation.ThreadChannelPrefix + s.utils.uuid()

	s.leftAsItIs(s.backend, s.customerID(), spec)
	s.leftAsItIs(s.device, s.customerID(), spec)
}

// A thread id with no row reads back an empty customer. A call that names no app must not match it.
func (s *ThreadConversationSuite) TestACallNamingNoAppDoesNotOwnAThreadWithNoRow() {
	spec := s.asked()
	spec.AgentID = conversation.ThreadChannelPrefix + s.utils.uuid()

	s.leftAsItIs(s.device, "", spec)
	s.leftAsItIs(s.backend, "", spec)
}
