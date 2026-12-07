package payload

import "github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"

// ErrAnonymousConversation refuses conversation_id to a caller whose user id nobody checked.
var ErrAnonymousConversation = apierr.Forbidden("conversation_id needs a verified caller: an anonymous caller " +
	"carries its conversation on by its session id")
