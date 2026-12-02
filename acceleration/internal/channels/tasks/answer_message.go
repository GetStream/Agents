// Package channelstasks defines typed async tasks owned by internal/channels.
package channelstasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeAnswerMessage processes one inbound channel message (WhatsApp/SMS/iMessage)
	// after the webhook request has acknowledged receipt with 202 Accepted.
	TypeAnswerMessage tasks.TaskType = "channels:answer_message"

	// Exceeds channels.runTimeout (10m) so a long turn finishes cleanly instead of
	// timing out the task and re-running.
	answerMessageTimeout = 12 * time.Minute
	// A turn cannot be safely repeated once started after claim.
	answerMessageRetries = 0
)

// AnswerMessage carries the channel account ID (never the webhook secret token or provider
// credentials) and the parsed inbound message for background answering.
type AnswerMessage struct {
	AccountID string `json:"account_id"`
	Kind      string `json:"kind"`
	MessageID string `json:"message_id"`
	From      string `json:"from"`
	To        string `json:"to"`
	Thread    string `json:"thread,omitempty"`
	Group     bool   `json:"group,omitempty"`
	Name      string `json:"name,omitempty"`
	Text      string `json:"text"`
	Media     int    `json:"media,omitempty"`
}

func (AnswerMessage) TaskType() tasks.TaskType { return TypeAnswerMessage }
func (AnswerMessage) Queue() tasks.Queue       { return tasks.QueueEvents }
func (AnswerMessage) Scope() tasks.Scope       { return tasks.ScopeShard }
func (AnswerMessage) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(answerMessageTimeout),
		tasks.WithMaxRetry(answerMessageRetries),
	}
}

// Processor answers an inbound channel message task.
type Processor interface {
	AnswerAsyncMessage(ctx context.Context, task AnswerMessage) error
}

// AnswerMessageHandler adapts Processor to async.Handler[AnswerMessage].
type AnswerMessageHandler struct {
	Processor Processor
}

func (h *AnswerMessageHandler) Handle(ctx context.Context, task AnswerMessage) error {
	return h.Processor.AnswerAsyncMessage(ctx, task)
}
