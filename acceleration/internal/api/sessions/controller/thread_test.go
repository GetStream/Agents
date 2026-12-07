package controller

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

const threadAgent = conversation.ThreadChannelPrefix + "0c9a4ad2-7a0a-4d0e-9d6a-3f2f6a3c1b11"

// A device that could write in a channel nobody could check might write in somebody else's thread. A backend is left
// as it was, because it may name the channel.
func (s *CreateSessionControllerSuite) TestADeviceIsBarredFromAChannelThatCannotBeChecked() {
	deviceID := reqctx.Identity{AppID: "app-1"}
	serverID := reqctx.Identity{AppID: "app-1", ServerSide: true}
	for _, id := range []string{threadAgent, " " + threadAgent, "THREAD-0C9A4AD2"} {
		spec := session.Spec{AgentID: id}

		device := ThreadConversation(s.device, s.closedStore(), s.logger, deviceID, &spec)
		server := ThreadConversation(s.server, s.closedStore(), s.logger, serverID, &spec)

		s.True(conversation.Barred(device, "agent:"+id), id)
		s.Equal(s.server, server, id)
		s.Equal(session.Spec{AgentID: id}, spec, "an id that could not be checked opens no thread")
	}
	s.Contains(s.logged.String(), `level=ERROR msg="could not tell whether an agent id names a thread channel" channel=`+threadAgent)
	s.Contains(s.logged.String(), "channel=THREAD-0C9A4AD2 ")
	s.Contains(s.logged.String(), `channel=" `+threadAgent+`"`)
}

// A voice session that names no agent id is keyed under its call id, so the call id is checked too.
func (s *CreateSessionControllerSuite) TestADeviceIsBarredFromTheThreadChannelItsCallIDNames() {
	spec := session.Spec{CallID: threadAgent}

	s.True(conversation.Barred(ThreadConversation(s.device, s.closedStore(), s.logger, reqctx.Identity{AppID: "app-1"}, &spec), "agent:"+threadAgent))
}

// Nothing is read for these, so they open when the database is down, and on a router without one.
func (s *CreateSessionControllerSuite) TestASessionOnNoThreadChannelIsLeftAsItIs() {
	deviceID := reqctx.Identity{AppID: "app-1"}
	for _, spec := range []session.Spec{
		{},
		{AgentID: "support-1"},
		{AgentID: threadAgent, ConversationID: "agent:other"},
		{Text: true, CallID: threadAgent},
	} {
		left := spec
		s.Equal(s.device, ThreadConversation(s.device, s.closedStore(), s.logger, deviceID, &left))
		s.Equal(spec, left)
	}
	spec := session.Spec{AgentID: threadAgent}
	s.Equal(s.device, ThreadConversation(s.device, nil, s.logger, deviceID, &spec))

	s.Empty(s.logged.String())
}
