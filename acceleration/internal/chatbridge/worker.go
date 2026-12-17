package chatbridge

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	bridgev1 "github.com/GetStream/protocol/protobuf/bridge/v1"
	"google.golang.org/protobuf/proto"

	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge"
	"github.com/GetStream/Vision-Agents/acceleration/internal/chatbridge/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// errNotHandled is a delivery of an event nothing acts on.
var errNotHandled = errors.New("chatbridge: nothing acts on this ChatBridge event")

// Worker acts on the deliveries Deliver queued: it sends each staff event to the external
// thread of its channel.
type Worker struct {
	Threads Threads
	Seen    Seen
	Sender  Sender
	Logger  *slog.Logger
}

// HandleChatBridgeDelivery implements chatbridgetasks.Handler.
func (w Worker) HandleChatBridgeDelivery(ctx context.Context, task chatbridgetasks.Deliver) error {
	req := &bridgev1.DeliverRequest{}
	if err := proto.Unmarshal(task.Request, req); err != nil {
		return tasks.SkipRetry(stack.Wrap(err))
	}
	if req.GetUserDeleted() != nil {
		// The router keeps nothing of a staff user to delete, so the task stays archived for the
		// day it does.
		return tasks.SkipRetry(errNotHandled)
	}
	_, channelID, _ := strings.Cut(req.GetChannelCid(), ":")
	thread, err := w.Threads.Get(ctx, channelID)
	if errors.Is(err, store.ErrNoChannelThread) {
		return nil
	}
	if err != nil {
		return err
	}
	// Chat froze or deleted the channel after the event was queued.
	if !thread.ClosedAt.IsZero() {
		return nil
	}
	switch event := req.GetEvent().(type) {
	case *bridgev1.DeliverRequest_MessageNew:
		return w.messageNew(ctx, task, req, thread, event.MessageNew)
	case *bridgev1.DeliverRequest_MessageRead:
		return w.Sender.SendReadReceipt(ctx, thread, event.MessageRead.GetLastReadMessageId())
	case *bridgev1.DeliverRequest_MessageReaction:
		emoji := event.MessageReaction.GetEmoji()
		// WhatsApp takes a reaction back with an empty emoji.
		if event.MessageReaction.GetRemoved() {
			emoji = ""
		}
		return w.Sender.SendStaffReaction(ctx, thread, req.GetIdempotencyKey(), event.MessageReaction.GetMessageId(), emoji)
	}
	return nil
}

// messageNew sends a staff message unless Chat deleted it after it was queued, and counts one
// sent after a newer message of its channel.
func (w Worker) messageNew(ctx context.Context, task chatbridgetasks.Deliver, req *bridgev1.DeliverRequest, thread store.ChannelThread,
	message *bridgev1.MessageNew) error {
	deleted, err := w.Seen.Seen(ctx, store.DeliveryScopeChatBridgeDeleted, deletedKey(task.StreamAppPK, message.GetMessageId()))
	if err != nil || deleted {
		return err
	}
	at := occurredAt(req)
	if at.Before(thread.BridgeSentAt) {
		outOfOrder.Inc()
		w.Logger.InfoContext(ctx, "sending a staff message after a newer one of its channel", "app_id", task.StreamAppPK,
			"channel", thread.ChannelID, "message", message.GetMessageId())
	}
	files := make([]string, 0, len(message.GetAttachments()))
	for _, attachment := range message.GetAttachments() {
		files = append(files, attachment.GetUrl())
	}
	err = w.Sender.SendStaffMessage(ctx, thread, channelbridge.StaffMessage{
		ID: message.GetMessageId(), Text: message.GetText(), Files: files, ReplyTo: message.GetReplyToMessageId(),
		CallbackData: message.GetCallbackData(), StreamAppPK: task.StreamAppPK,
	})
	if err != nil {
		return err
	}
	if err := w.Threads.SetBridgeSent(ctx, thread.ChannelID, at); err != nil {
		w.Logger.WarnContext(ctx, "could not record when a sent staff message was written", "channel", thread.ChannelID, "error", err)
	}
	return nil
}
