package conversation

import (
	"context"
	"errors"
	"testing"
	"time"

	getstream "github.com/GetStream/getstream-go/v5"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
)

// TemplateSentSuite covers the mark a reply keeps when its turn sent the person a WhatsApp
// template (MarkTemplateSent), read back by a conversation opened again (commandsIn).
type TemplateSentSuite struct {
	suite.Suite
	chat   *chatStore
	client *getstream.Stream
}

func TestTemplateSentSuite(t *testing.T) { suite.Run(t, new(TemplateSentSuite)) }

// templateRun is the follow-up id a scheduled delivery uses.
const templateRun = ReadBackPrefix + "run-a"

// opened is a conversation in a fresh chat, with the follow-up templateRun begun.
func (s *TemplateSentSuite) opened() *Conversation {
	s.chat, s.client = newChat(s.T())
	service := NewForChat(s.client)
	s.T().Cleanup(service.Close)
	c, _, _, err := service.Open(context.Background(), "customer", "support-agent", "")
	s.Require().NoError(err)
	_, err = c.BeginFollowUp(templateRun, "Confirm the order", "")
	s.Require().NoError(err)
	return c
}

// reopened is the conversation cid as another process opens it, with nothing kept in memory.
func (s *TemplateSentSuite) reopened(cid string) *Conversation {
	restarted := NewForChat(s.client)
	s.T().Cleanup(restarted.Close)
	reopened, _, _, err := restarted.Open(context.Background(), "customer", "support-agent", cid)
	s.Require().NoError(err)
	return reopened
}

// A template sent during a follow-up's turn is read back after a reopen, so a scheduled delivery
// tried again on another router knows the person got it. Defect caught: the mark kept only in
// memory, and a retried run failing with outside_window after the template went out.
func (s *TemplateSentSuite) TestATemplateSentIsReadBackAfterAReopen() {
	c := s.opened()
	c.MarkTemplateSent(s.maySend(c))
	s.True(c.FollowUpSentTemplate(templateRun), "the attempt that ran the turn knows at once")
	c.Observe(agent.Responded{})
	saved(s.T(), c)

	s.True(s.reopened(c.CID()).FollowUpSentTemplate(templateRun))
}

// The control: a follow-up whose turn sent no template reads as none, before and after a reopen.
func (s *TemplateSentSuite) TestAReplyWithoutATemplateReadsAsNone() {
	c := s.opened()
	c.Observe(agent.Responded{})
	saved(s.T(), c)

	s.False(c.FollowUpSentTemplate(templateRun))
	s.False(s.reopened(c.CID()).FollowUpSentTemplate(templateRun))
}

// maySend is the reply of c that may send a template, and fails the test when there is none.
func (s *TemplateSentSuite) maySend(c *Conversation) TemplateReply {
	reply, may := c.MaySendTemplate()
	s.Require().True(may, "the open reply may send a template")
	return reply
}

// A template whose send began while the reply was open, and went out after an error ended the
// reply, is kept on the follow-up: the person got it. The ended reply still sends no other one.
// Defect caught: the mark dropped because the reply had finished, so a scheduled run fails with
// outside_window for good though the person got the template.
func (s *TemplateSentSuite) TestATemplateThatWentOutAfterAnErrorEndedTheReplyIsKept() {
	c := s.opened()
	reply := s.maySend(c)
	c.Observe(agent.Error{Err: errors.New("harness: compact conversation: 4 tasks are already running"), Context: "compaction"})

	c.MarkTemplateSent(reply)

	s.True(c.FollowUpSentTemplate(templateRun))
	_, may := c.MaySendTemplate()
	s.False(may, "the ended reply sends no other template")
}

// A template marked for a reply that is no longer the one being written marks only its own
// follow-up. Defect caught: a late tool result marking the next reply, which then may send no
// template and reads as delivered.
func (s *TemplateSentSuite) TestAMarkForAnEarlierReplyLeavesTheNextOneAlone() {
	c := s.opened()
	reply := s.maySend(c)
	c.Observe(agent.Responded{})
	saved(s.T(), c)
	next := ReadBackPrefix + "run-b"
	_, err := c.BeginFollowUp(next, "Remind them of the order", "")
	s.Require().NoError(err)

	c.MarkTemplateSent(reply)

	s.True(c.FollowUpSentTemplate(templateRun))
	s.False(c.FollowUpSentTemplate(next))
	s.maySend(c)
}

// An open reply may send one template, and no other once it is marked. Defect caught: the check
// reading a reply as able to send after its template went out.
func (s *TemplateSentSuite) TestAnOpenReplyMaySendOneTemplate() {
	c := s.opened()

	c.MarkTemplateSent(s.maySend(c))

	_, may := c.MaySendTemplate()
	s.False(may)
}

// A reply that an error ended while its turn still runs tools may send no template, as the
// turn goes on after a failed compaction (agent.fail). Defect caught: the ended reply never
// marked, so each later call of the turn sends one more template.
func (s *TemplateSentSuite) TestAReplyAnErrorEndedMaySendNoTemplate() {
	c := s.opened()

	c.Observe(agent.Error{Err: errors.New("harness: compact conversation: 4 tasks are already running"), Context: "compaction"})

	_, may := c.MaySendTemplate()
	s.False(may)
}

// A template that may have gone out for a reply that is no longer the one being written leaves the
// next reply free to send one. Defect caught: a late answer for the earlier reply stopping the
// next reply's template.
func (s *TemplateSentSuite) TestAnUnconfirmedMarkForAnEarlierReplyLeavesTheNextOneAlone() {
	c := s.opened()
	reply := s.maySend(c)
	c.Observe(agent.Responded{})
	saved(s.T(), c)
	_, err := c.BeginFollowUp(ReadBackPrefix+"run-b", "Remind them of the order", "")
	s.Require().NoError(err)

	s.Error(c.MarkTemplateUnconfirmed(reply))

	s.maySend(c)
	s.False(c.FollowUpTemplateUnconfirmed(templateRun))
}

// A template that may have gone out ends the reply's templates, but does not count as sent.
// Defects caught: a second template after a send whose answer was lost, or that send recording a
// scheduled run delivered though the person may not have got it.
func (s *TemplateSentSuite) TestAnUnconfirmedTemplateEndsTheRepliesTemplatesButIsNotSent() {
	c := s.opened()

	s.Require().NoError(c.MarkTemplateUnconfirmed(s.maySend(c)))

	_, may := c.MaySendTemplate()
	s.False(may)
	s.False(c.FollowUpSentTemplate(templateRun))
	s.True(c.FollowUpTemplateUnconfirmed(templateRun))
}

// storedMark is the value of field on the message id as Stream holds it, nil when it holds none.
func (s *TemplateSentSuite) storedMark(id, field string) any {
	s.chat.mu.Lock()
	defer s.chat.mu.Unlock()
	custom, _ := s.chat.messages[id]["custom"].(map[string]any)
	return custom[field]
}

// A send's mark is in Stream when MarkTemplateUnconfirmed returns, and a router that stopped then
// leaves a reply that reads back as interrupted with a template that may have gone out. Defect
// caught: the mark kept in memory until the reply ends, so a retried scheduled run sends a second
// template after the router died mid-send.
func (s *TemplateSentSuite) TestATemplateBeingSentIsInStreamBeforeTheSend() {
	c := s.opened()
	reply := s.maySend(c)

	s.Require().NoError(c.MarkTemplateUnconfirmed(reply))

	s.Equal(true, s.storedMark(current(c).ID, templateUnconfirmedField))
	r := s.reopened(c.CID())
	state, _, _ := r.FollowUpReply(templateRun)
	s.Equal("interrupted", state)
	s.True(r.FollowUpTemplateUnconfirmed(templateRun))
	s.False(r.FollowUpSentTemplate(templateRun))
}

// A template Meta took is in Stream when MarkTemplateSent returns, while the reply is still being
// written, and reads back as sent after the router stopped. Defect caught: the sent mark written
// only with the finished reply, so a run cut off after the send fails though the person got it.
func (s *TemplateSentSuite) TestASentTemplateIsInStreamBeforeTheReplyEnds() {
	c := s.opened()
	reply := s.maySend(c)
	s.Require().NoError(c.MarkTemplateUnconfirmed(reply))

	c.MarkTemplateSent(reply)

	s.Equal(true, s.storedMark(current(c).ID, templateSentField))
	r := s.reopened(c.CID())
	state, _, _ := r.FollowUpReply(templateRun)
	s.Equal("interrupted", state)
	s.True(r.FollowUpSentTemplate(templateRun))
}

// A template Meta refused takes the mark back, in memory and in Stream, so the reply may send
// another and a reopen reads none. Defect caught: a refused template counted as one that may have
// gone out, so a cut-off run that sent nothing ends outside_window rather than running again.
func (s *TemplateSentSuite) TestARefusedTemplateTakesTheMarkBack() {
	c := s.opened()
	reply := s.maySend(c)
	s.Require().NoError(c.MarkTemplateUnconfirmed(reply))

	c.MarkTemplateNotSent(reply)

	s.maySend(c)
	s.False(c.FollowUpTemplateUnconfirmed(templateRun))
	s.Require().Eventually(func() bool { return s.storedMark(current(c).ID, templateUnconfirmedField) == false },
		8*time.Second, 20*time.Millisecond, "Stream still holds the mark")
	s.False(s.reopened(c.CID()).FollowUpTemplateUnconfirmed(templateRun))
}

// A mark Stream does not take is taken back, and the caller is told not to send. Defect caught: a
// template sent with no mark in Stream, which a router that stops then leaves for a retry to send
// again.
func (s *TemplateSentSuite) TestAMarkStreamDoesNotTakeRefusesTheSend() {
	c := s.opened()
	reply := s.maySend(c)
	saved(s.T(), c)
	s.chat.mu.Lock()
	s.chat.fail = true
	s.chat.mu.Unlock()

	err := c.MarkTemplateUnconfirmed(reply)

	s.Error(err)
	s.False(c.FollowUpTemplateUnconfirmed(templateRun))
	s.maySend(c)
}

// A conversation whose service is closing sends no template, since nothing it marks reaches Stream
// any more. Defect caught: the mark written after the router began to stop, or the send let through
// with no mark.
func (s *TemplateSentSuite) TestAClosingConversationRefusesASend() {
	c := s.opened()
	reply := s.maySend(c)
	c.service.Close()

	s.Error(c.MarkTemplateUnconfirmed(reply))
}

// A follow-up answered again after its first turn was abandoned keeps the send the first turn
// started, whatever the later message says. Defect caught: the later message's missing mark
// overwriting the earlier one after a reopen, so a retry sends a second template.
func (s *TemplateSentSuite) TestASendAnEarlierTurnOfTheFollowUpStartedIsKept() {
	c := s.opened()
	s.Require().NoError(c.MarkTemplateUnconfirmed(s.maySend(c)))
	c.Observe(agent.Responded{})
	saved(s.T(), c)
	c.AbandonFollowUp(templateRun)
	_, err := c.BeginFollowUp(templateRun, "Confirm the order", "")
	s.Require().NoError(err)
	c.Observe(agent.Responded{})
	saved(s.T(), c)

	s.True(s.reopened(c.CID()).FollowUpTemplateUnconfirmed(templateRun))
}

// The control: a reply that never started a send writes no template field, as before the mark
// existed. Defect caught: every agent message carrying the field.
func (s *TemplateSentSuite) TestAReplyThatSentNoTemplateWritesNoMark() {
	c := s.opened()
	c.Observe(agent.Responded{})
	saved(s.T(), c)

	s.Nil(s.storedMark(current(c).ID, templateUnconfirmedField))
	s.Nil(s.storedMark(current(c).ID, templateSentField))
}

// A follow-up answered again after its first turn was abandoned keeps the template the first
// turn sent: the person got it, whatever the later message says. Defect caught: the later
// message's missing mark overwriting the earlier one after a reopen.
func (s *TemplateSentSuite) TestATemplateAnEarlierTurnOfTheFollowUpSentIsKept() {
	c := s.opened()
	c.MarkTemplateSent(s.maySend(c))
	c.Observe(agent.Responded{})
	saved(s.T(), c)
	c.AbandonFollowUp(templateRun)
	_, err := c.BeginFollowUp(templateRun, "Confirm the order", "")
	s.Require().NoError(err)
	c.Observe(agent.Responded{})
	saved(s.T(), c)

	s.True(s.reopened(c.CID()).FollowUpSentTemplate(templateRun))
}

// forgedByMember has a member write a copy of c's ended reply into the chat with field set to
// true, as a member who may write messages in the channel can.
func (s *TemplateSentSuite) forgedByMember(c *Conversation, field string) {
	c.Observe(agent.Responded{})
	saved(s.T(), c)
	id := current(c).ID
	s.chat.mu.Lock()
	defer s.chat.mu.Unlock()
	copied := map[string]any{}
	for key, value := range s.chat.messages[id] {
		copied[key] = value
	}
	custom := map[string]any{}
	for key, value := range copied["custom"].(map[string]any) {
		custom[key] = value
	}
	custom[field] = true
	copied["custom"], copied["id"], copied["user"] = custom, "forged-"+id, map[string]any{"id": "mallory"}
	s.chat.messages["forged-"+id] = copied
	s.chat.order = append(s.chat.order, "forged-"+id)
}

// A member who writes a copy of the reply with the mark does not make a template sent: only a
// reply the agent wrote is read. Defect caught: a member's forged message marking a run delivered.
func (s *TemplateSentSuite) TestAMembersForgedMarkIsNotRead() {
	c := s.opened()
	s.forgedByMember(c, templateSentField)

	s.False(s.reopened(c.CID()).FollowUpSentTemplate(templateRun))
}

// A member's copy of the reply with the mark of a send in progress is not read either. Defect
// caught: a member's forged message stopping a scheduled run for good, with no turn.
func (s *TemplateSentSuite) TestAMembersForgedUnconfirmedMarkIsNotRead() {
	c := s.opened()
	s.forgedByMember(c, templateUnconfirmedField)

	s.False(s.reopened(c.CID()).FollowUpTemplateUnconfirmed(templateRun))
}
