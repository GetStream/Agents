package conversation

import (
	"context"
	"net/http"
	"slices"
	"strings"

	getstream "github.com/GetStream/getstream-go/v5"
)

// ModerationBlocked is emitted when Stream Moderation blocks a message written for the
// conversation (either the user's message or the agent's final reply).
type ModerationBlocked struct {
	CID       string   `json:"conversation_id"`
	MessageID string   `json:"message_id"`
	CommandID string   `json:"request_id,omitempty"`
	Role      string   `json:"role"`
	Action    string   `json:"action,omitempty"`
	Labels    []string `json:"labels,omitempty"`
}

// updateMessagePartialRequest matches getstream.UpdateMessagePartialRequest with force_moderation
// added so server-side partial updates can opt into Stream Moderation before the SDK exposes it.
type updateMessagePartialRequest struct {
	SkipEnrichUrl   *bool                  `json:"skip_enrich_url,omitempty"`
	SkipPush        *bool                  `json:"skip_push,omitempty"`
	UserID          *string                `json:"user_id,omitempty"`
	Unset           []string               `json:"unset"`
	Set             map[string]any         `json:"set"`
	User            *getstream.UserRequest `json:"user,omitempty"`
	ForceModeration *bool                  `json:"force_moderation,omitempty"`
}

// UpdateMessagePartialWithModeration sends a partial message update to Stream Chat, adding
// force_moderation: true when forceModeration is set.
func UpdateMessagePartialWithModeration(
	ctx context.Context,
	client *getstream.Stream,
	id string,
	request *getstream.UpdateMessagePartialRequest,
	forceModeration bool,
) (*getstream.StreamResponse[getstream.UpdateMessagePartialResponse], error) {
	if !forceModeration {
		return client.Chat().UpdateMessagePartial(ctx, id, request)
	}
	wire := updateMessagePartialRequest{
		SkipEnrichUrl:   request.SkipEnrichUrl,
		SkipPush:        request.SkipPush,
		UserID:          request.UserID,
		Unset:           request.Unset,
		Set:             request.Set,
		User:            request.User,
		ForceModeration: new(true),
	}
	var result getstream.UpdateMessagePartialResponse
	return getstream.MakeRequest[updateMessagePartialRequest, getstream.UpdateMessagePartialResponse](
		client.Client,
		ctx,
		http.MethodPut,
		"/api/v2/chat/messages/{id}",
		nil,
		&wire,
		&result,
		map[string]string{"id": id},
	)
}

// ModerationBlocks reports whether a Stream Chat moderation result has a blocking action (bounce or remove).
func ModerationBlocks(mod *getstream.ModerationV2Response) bool {
	if mod == nil {
		return false
	}
	return strings.EqualFold(mod.Action, "bounce") || strings.EqualFold(mod.Action, "remove")
}

// MessageBlocked reports whether Stream Chat returned a moderation-blocked message
// (type "error" or a bounce/remove moderation action), along with its action and triggered labels.
func MessageBlocked(msg *getstream.MessageResponse) (blocked bool, action string, labels []string) {
	if msg == nil {
		return false, "", nil
	}
	return messageFieldsBlocked(msg.Type, msg.Moderation)
}

func messageFieldsBlocked(msgType string, mod *getstream.ModerationV2Response) (blocked bool, action string, labels []string) {
	if msgType != "error" && !ModerationBlocks(mod) {
		return false, "", nil
	}
	if mod != nil {
		action = strings.ToLower(strings.TrimSpace(mod.Action))
		labels = moderationLabels(mod)
	}
	return true, action, labels
}

func moderationLabels(mod *getstream.ModerationV2Response) []string {
	if mod == nil {
		return nil
	}
	seen := map[string]struct{}{}
	var labels []string
	add := func(label string) {
		label = strings.TrimSpace(label)
		if label == "" {
			return
		}
		if _, ok := seen[label]; ok {
			return
		}
		seen[label] = struct{}{}
		labels = append(labels, label)
	}
	for _, h := range mod.TextHarms {
		add(h)
	}
	for _, h := range mod.ImageHarms {
		add(h)
	}
	for _, b := range mod.BlocklistsMatched {
		add(b)
	}
	if mod.BlocklistMatched != nil {
		add(*mod.BlocklistMatched)
	}
	if mod.SemanticFilterMatched != nil {
		add(*mod.SemanticFilterMatched)
	}
	if mod.PlatformCircumvented != nil && *mod.PlatformCircumvented {
		add("platform_circumvention")
	}
	slices.Sort(labels)
	return labels
}
