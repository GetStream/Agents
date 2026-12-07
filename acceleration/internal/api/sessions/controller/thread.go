package controller

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/chatlog"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// ThreadConversation holds a text session asked for on a thread channel, by its agent id, on
// that channel: an agent id that names one of the customer's thread channels keeps the
// session's conversation there, so its replies land in the thread, not in a support channel
// of its own. It returns ctx carrying the Router's word for that one channel
// (conversation.RouterOpensThread), the only way a thread channel opens. Anything else is
// left as it is: a conversation_id the request named opens no thread channel.
//
// Only the customer's backend names a thread channel: the people in the thread are not the
// device's to read or write as. A device naming one is answered as for an agent id no
// thread channel has: its text session keeps a support channel of its own, and ctx bars its
// voice transcript from the thread channel (conversation.BarThread), so nothing it is told
// says the thread exists.
//
// The agent id is the one the session is keyed under (Spec.KeyedAgentID): a voice session
// that names none is keyed under its call id, which Normalize gives it later.
//
//	caller    agent id                        session
//	backend   the customer's thread channel   conversation in the thread channel
//	device    the customer's thread channel   as for an unknown id; no transcript there
//	device    unreadable: channel_threads     barred, as if it were one
//	device    a thread channel in other case  barred, as if it were the channel
//	anyone    anything else                   as it was
//
// The id is compared trimmed and case-folded. Whether Stream Chat treats channel ids that
// differ in case, or in spaces around them, as one channel is unverified, so a device naming
// THREAD-<uuid> or " thread-<uuid>" as its agent id is kept out as if it named the thread
// channel: fail closed. (A call id is trimmed by Normalize itself, through KeyedAgentID.)
// Thread channel ids are always lower case (channelbridge: thread- and uuid.NewString), so
// the row is read by the folded id. The bar is on the id exactly as the session is keyed
// under it, which is where its transcript goes.
func ThreadConversation(ctx context.Context, st *store.Store, logger *slog.Logger, identity reqctx.Identity, spec *session.Spec) context.Context {
	keyed := spec.KeyedAgentID()
	folded := strings.ToLower(strings.TrimSpace(keyed))
	if st == nil || spec.ConversationID != "" || !strings.HasPrefix(folded, conversation.ThreadChannelPrefix) {
		return ctx
	}
	cid := chatlog.ChannelType + ":" + keyed
	thread, err := st.ChannelThreads.Get(ctx, folded)
	if err != nil && !errors.Is(err, store.ErrNoChannelThread) {
		// Whether it is a thread channel is not known, so a device is kept out of it.
		logger.Error("could not tell whether an agent id names a thread channel", "channel", keyed, "error", err)
		if !identity.ServerSide {
			return conversation.BarThread(ctx, cid)
		}
		return ctx
	}
	if err != nil || thread.CustomerID != identity.AppID {
		return ctx
	}
	if !identity.ServerSide {
		return conversation.BarThread(ctx, cid)
	}
	// The backend opens the thread channel by its exact id, as at base.
	if !spec.Text || !spec.PersistConversation || keyed != thread.ChannelID {
		return ctx
	}
	spec.ConversationID = cid
	spec.Thread = true
	// A resumed conversation names its own agent (Spec.Normalize).
	spec.AgentID = ""
	return conversation.RouterOpensThread(ctx, spec.ConversationID)
}
