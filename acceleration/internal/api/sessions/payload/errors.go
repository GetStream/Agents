package payload

import "github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"

// ErrDeviceMemoryUser refuses an end user's device naming whose memories the session reads.
var ErrDeviceMemoryUser = apierr.Forbidden("memory.user_id is sent server-side unless it is the caller's own " +
	"user id: a session reads and writes the memories of the user it names")

// ErrAnonymousMemory refuses memory to a caller whose user id nobody checked.
var ErrAnonymousMemory = apierr.Forbidden("memory needs a signed-in user: an anonymous caller's name is a claim " +
	"nobody checked, so the memories kept under it could be anyone's")

// ErrAnonymousConversation refuses conversation_id to a caller whose user id nobody checked.
var ErrAnonymousConversation = apierr.Forbidden("conversation_id needs a verified caller: an anonymous caller " +
	"carries its conversation on by its session id")
