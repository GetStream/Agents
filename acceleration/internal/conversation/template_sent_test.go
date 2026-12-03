package conversation

import (
	"context"
	"errors"
	"testing"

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
	c.MarkTemplateSent()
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

// A mark after the reply finished belongs to no turn of this follow-up, so it is not kept.
// Defect caught: a late tool result marking a reply whose turn never sent the template.
func (s *TemplateSentSuite) TestAMarkAfterTheReplyFinishedIsNotKept() {
	c := s.opened()
	c.Observe(agent.Responded{})
	saved(s.T(), c)

	c.MarkTemplateSent()

	s.False(c.FollowUpSentTemplate(templateRun))
}

// An open reply may send one template, and no other once it is marked. Defect caught: the check
// reading a reply as able to send after its template went out.
func (s *TemplateSentSuite) TestAnOpenReplyMaySendOneTemplate() {
	c := s.opened()
	s.True(c.MaySendTemplate(), "before the template")

	c.MarkTemplateSent()

	s.False(c.MaySendTemplate())
}

// A reply that an error ended while its turn still runs tools may send no template, as the
// turn goes on after a failed compaction (agent.fail). Defect caught: the ended reply never
// marked, so each later call of the turn sends one more template.
func (s *TemplateSentSuite) TestAReplyAnErrorEndedMaySendNoTemplate() {
	c := s.opened()

	c.Observe(agent.Error{Err: errors.New("harness: compact conversation: 4 tasks are already running"), Context: "compaction"})

	s.False(c.MaySendTemplate())
}

// A template that may have gone out ends the reply's templates, but does not count as sent.
// Defects caught: a second template after a send whose answer was lost, or that send recording a
// scheduled run delivered though the person may not have got it.
func (s *TemplateSentSuite) TestAnUnconfirmedTemplateEndsTheRepliesTemplatesButIsNotSent() {
	c := s.opened()

	c.MarkTemplateUnconfirmed()

	s.False(c.MaySendTemplate())
	s.False(c.FollowUpSentTemplate(templateRun))
}

// A follow-up answered again after its first turn was abandoned keeps the template the first
// turn sent: the person got it, whatever the later message says. Defect caught: the later
// message's missing mark overwriting the earlier one after a reopen.
func (s *TemplateSentSuite) TestATemplateAnEarlierTurnOfTheFollowUpSentIsKept() {
	c := s.opened()
	c.MarkTemplateSent()
	c.Observe(agent.Responded{})
	saved(s.T(), c)
	c.AbandonFollowUp(templateRun)
	_, err := c.BeginFollowUp(templateRun, "Confirm the order", "")
	s.Require().NoError(err)
	c.Observe(agent.Responded{})
	saved(s.T(), c)

	s.True(s.reopened(c.CID()).FollowUpSentTemplate(templateRun))
}

// A member who writes a copy of the reply with the mark does not make a template sent: only a
// reply the agent wrote is read. Defect caught: a member's forged message marking a run delivered.
func (s *TemplateSentSuite) TestAMembersForgedMarkIsNotRead() {
	c := s.opened()
	c.Observe(agent.Responded{})
	saved(s.T(), c)
	id := current(c).ID
	s.chat.mu.Lock()
	copied := map[string]any{}
	for key, value := range s.chat.messages[id] {
		copied[key] = value
	}
	custom := map[string]any{}
	for key, value := range copied["custom"].(map[string]any) {
		custom[key] = value
	}
	custom[templateSentField] = true
	copied["custom"], copied["id"], copied["user"] = custom, "forged-"+id, map[string]any{"id": "mallory"}
	s.chat.messages["forged-"+id] = copied
	s.chat.order = append(s.chat.order, "forged-"+id)
	s.chat.mu.Unlock()

	s.False(s.reopened(c.CID()).FollowUpSentTemplate(templateRun))
}
