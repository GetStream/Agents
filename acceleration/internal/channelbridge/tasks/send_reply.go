// Package bridgetasks defines typed async tasks for the external channel bridge.
package bridgetasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sandbox"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeSendReply is the stable wire name for delivering a finished agent reply to an external thread.
	TypeSendReply tasks.TaskType = "channelbridge:send_reply"

	// Exceeds Bridge.reply's worst-case inner backoff (4 sends x 20s + 42s waits).
	// Bridge.reply performs its own retry schedule so the asynq task does not multiply retries.
	sendReplyTimeout = 3 * time.Minute
	sendReplyRetries = 0
)

// SendReply delivers an agent's finished reply to the linked external channel (Slack, WhatsApp, SMS, etc.).
type SendReply struct {
	Customer  string               `json:"customer"`
	CID       string               `json:"cid"`
	MessageID string               `json:"message_id"`
	CommandID string               `json:"command_id,omitempty"`
	Text      string               `json:"text"`
	Files     []sandbox.Attachment `json:"files,omitempty"`
}

func (SendReply) TaskType() tasks.TaskType { return TypeSendReply }
func (SendReply) Queue() tasks.Queue       { return tasks.QueueWebhooks }
func (SendReply) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (SendReply) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(sendReplyTimeout),
		tasks.WithMaxRetry(sendReplyRetries),
	}
}

// FinishedReply converts the wire task back to conversation.FinishedReply.
func (t SendReply) FinishedReply() conversation.FinishedReply {
	return conversation.FinishedReply{
		Customer:  t.Customer,
		CID:       t.CID,
		MessageID: t.MessageID,
		CommandID: t.CommandID,
		Text:      t.Text,
		Files:     t.Files,
	}
}

// ReplySender sends a finished reply to its external provider thread.
type ReplySender interface {
	SendAsyncReply(ctx context.Context, reply conversation.FinishedReply) error
}

// SendReplyHandler adapts ReplySender to async.Handler[SendReply].
type SendReplyHandler struct {
	Sender ReplySender
}

func (h *SendReplyHandler) Handle(ctx context.Context, task SendReply) error {
	return h.Sender.SendAsyncReply(ctx, task.FinishedReply())
}
