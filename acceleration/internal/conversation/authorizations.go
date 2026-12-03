package conversation

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/sandbox"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// MarshalJSON writes a message's connector authorizations as connector_authorization
// attachments after its tool_calling ones, the same attachment a Chat channel's copy of the
// message carries.
func (m Message) MarshalJSON() ([]byte, error) {
	type plain Message
	attachments := make([]any, 0, len(m.Tools)+len(m.ConnectorAuthorizations))
	for _, tool := range m.Tools {
		attachments = append(attachments, tool)
	}
	for _, authorization := range m.ConnectorAuthorizations {
		attachments = append(attachments, authorization)
	}
	return json.Marshal(struct {
		plain
		Attachments []any `json:"attachments"`
	}{plain(m), attachments})
}

// BeginFollowUp records a reply nobody wrote a message for, such as the one that carries on
// once the login a reply asked for is made. text is what the model is told instead, which
// the conversation never shows. The id is the caller's own, chosen so that a follow-up
// delivered twice (a worker that died mid-delivery and was replaced) is answered Duplicate
// and started once: the ledger holds it in this process, and after a restart commandsIn
// rebuilds it from the reply Stream holds. writer is the Stream user whose message it answers
// in a channel of a type an agent config answers in (agent.WriterOf), empty otherwise.
func (c *Conversation) BeginFollowUp(id, text, writer string) (CommandReceipt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return CommandReceipt{}, stack.Wrap(errors.New("conversation is not open"))
	}
	if !validCommandID.MatchString(id) {
		return CommandReceipt{}, stack.Wrap(errors.New("invalid follow-up ID"))
	}
	if previous, ok := c.data.Commands[id]; ok {
		receipt := previous.CommandReceipt
		receipt.Duplicate = true
		return receipt, nil
	}
	if c.data.Current != nil && c.data.Current.FinishedAt == nil {
		return CommandReceipt{}, stack.Wrap(ErrResponseRunning)
	}
	now := time.Now().UTC()
	question := ""
	if c.data.Current != nil {
		question = c.data.Current.QuestionID
	}
	a := Message{ID: uuid.NewString(), CommandID: id, Role: "assistant", TextLayout: 1, QuestionID: question, State: "thinking", StartedAt: now, StateStartedAt: now, Tools: []Tool{}}
	receipt := CommandReceipt{CommandID: id, AssistantMessageID: a.ID, State: a.State}
	if c.data.Commands == nil {
		c.data.Commands = map[string]commandRecord{}
	}
	c.data.Commands[id] = commandRecord{CommandReceipt: receipt, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(text))), Initiator: c.data.Owner, Writer: writer}
	c.data.Current = &a
	c.reasoning = liveReasoning{}
	c.data.Pending = append(c.data.Pending, operation{Message: a, Create: true})
	c.publish(a)
	return receipt, nil
}

// AbandonFollowUp cancels a follow-up whose turn never started and forgets its id, so the
// same follow-up delivered again starts rather than being answered Duplicate with nothing
// run for it.
func (c *Conversation) AbandonFollowUp(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.data.Current; m != nil && m.CommandID == id {
		c.finish("cancelled")
	}
	delete(c.data.Commands, id)
}

// FollowUpReply is how the reply to the follow-up under id stands: its state and, once it
// has finished, what it said. known is false for an id the conversation does not hold.
func (c *Conversation) FollowUpReply(id string) (state, text string, known bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	record, known := c.data.Commands[id]
	return record.State, record.Reply, known
}

// FollowUpFailure is the error the reply to the follow-up under id failed on, as the
// agent.Error that ended it carried. It is nil for a reply that has not failed. Of one that failed
// before the conversation was opened again, only a refusal for money is read back (commandsIn), as
// its kind alone.
func (c *Conversation) FollowUpFailure(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.data.Commands[id].Failure
}

// FollowUpFinished is the reply to the follow-up under id as OnFinishedReply tells it, with
// its files, for a follow-up delivered again to send rather than run twice. One the
// conversation does not hold has no message id, text or files.
func (c *Conversation) FollowUpFinished(id string) FinishedReply {
	c.mu.Lock()
	defer c.mu.Unlock()
	record := c.data.Commands[id]
	return FinishedReply{Customer: c.data.Customer, CID: c.data.CID, MessageID: record.AssistantMessageID, CommandID: id,
		Text: record.Reply, Files: append([]sandbox.Attachment(nil), record.Files...)}
}

// TemplateReply is the reply a WhatsApp template is sent for, as MaySendTemplate let it send one.
type TemplateReply struct {
	message, command string
}

// MarkTemplateSent records that reply sent its person a WhatsApp template. Past WhatsApp's 24-hour
// window a template is the only message that reaches the person, so a scheduled delivery reads the
// mark to know its turn reached them (FollowUpSentTemplate). An error can end the reply while the
// template is still being sent, and the person gets the template all the same, so the reply's
// command keeps the mark even then. The reply's message is marked too while it is the one in
// memory, so whatever saves it next keeps the mark.
func (c *Conversation) MarkTemplateSent(reply TemplateReply) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.data.Current; m != nil && m.ID == reply.message {
		m.templateSent = true
	}
	if record, ok := c.data.Commands[reply.command]; ok {
		record.TemplateSent = true
		c.data.Commands[reply.command] = record
	}
}

// MarkTemplateUnconfirmed records that reply may have sent its person a WhatsApp template: the
// send went out, and no answer says what Meta did with it. The reply sends no other template, but
// a scheduled delivery does not count this one as reaching the person (FollowUpSentTemplate),
// since the person may not have got it.
func (c *Conversation) MarkTemplateUnconfirmed(reply TemplateReply) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.data.Current; m != nil && m.ID == reply.message {
		m.templateUnconfirmed = true
	}
}

// MaySendTemplate returns the reply being written when it may still send its person a WhatsApp
// template: it has sent none (MarkTemplateSent), and none may have gone out
// (MarkTemplateUnconfirmed). A new turn starts a new reply, so it can send one again. A reply that
// has ended may send none, because its turn can still run tools after an error ended it.
func (c *Conversation) MaySendTemplate() (TemplateReply, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.data.Current
	if m == nil || m.FinishedAt != nil || m.templateSent || m.templateUnconfirmed {
		return TemplateReply{}, false
	}
	return TemplateReply{message: m.ID, command: m.CommandID}, true
}

// FollowUpSentTemplate is whether the turn of the follow-up under id sent its person a WhatsApp
// template (MarkTemplateSent). A conversation opened again reads it back from the reply's message,
// which holds the mark only when the message was saved after it. A mark made after an error ended
// the reply can therefore be lost on a reopen.
func (c *Conversation) FollowUpSentTemplate(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.data.Commands[id].TemplateSent
}

// rememberAsked keeps a finished reply that asked for a login, to mark it once the login is
// made. Only the latest few are kept: an older button is one nobody is waiting on.
func (c *Conversation) rememberAsked(m Message) {
	if len(m.ConnectorAuthorizations) == 0 {
		return
	}
	m.ConnectorAuthorizations = append([]ConnectorAuthorization{}, m.ConnectorAuthorizations...)
	c.asked = append(c.asked, m)
	if len(c.asked) > maxAsked {
		c.asked = c.asked[len(c.asked)-maxAsked:]
	}
}

const maxAsked = 10
