package payload

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

// ErrDeviceMemoryUser refuses an end user's device naming whose memories the session reads.
var ErrDeviceMemoryUser = apierr.Forbidden("memory.user_id is sent server-side unless it is the caller's own " +
	"user id: a session reads and writes the memories of the user it names")

// ErrAnonymousMemory refuses memory to a caller whose user id nobody checked.
var ErrAnonymousMemory = apierr.Forbidden("memory needs a signed-in user: an anonymous caller's name is a claim " +
	"nobody checked, so the memories kept under it could be anyone's")

// ErrDeviceAgentUser refuses an end user's device naming the user the agent joins and writes as.
var ErrDeviceAgentUser = apierr.Forbidden("user_id is sent server-side unless it is the default " +
	session.DefaultUserID + " or the caller's own user id: the agent joins the call and writes " +
	"Chat messages as the user it names, which a device may not choose for somebody else")

// ErrDeviceAgentUserName refuses an end user's device naming the agent's display name.
var ErrDeviceAgentUserName = apierr.Forbidden("user_name is sent server-side unless it is the default " +
	session.DefaultUserName + ": it is stored as the name of the Chat user the agent writes as, " +
	"which a device may not rename")

// ErrDeviceAgentID refuses an agent id named by an end user's device.
var ErrDeviceAgentID = apierr.Forbidden("agent_id is sent server-side: the agent's Chat messages and the " +
	"channel it keeps are written as it, which a device may not choose")

// ErrAnonymousConversation refuses conversation_id to a caller whose user id nobody checked.
var ErrAnonymousConversation = apierr.Forbidden("conversation_id needs a verified caller: an anonymous caller " +
	"carries its conversation on by its session id")
