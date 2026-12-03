//go:build integration

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge"
	"github.com/GetStream/Vision-Agents/acceleration/internal/chatlog"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/scheduling"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// A task that comes due more than a day after the person last wrote on WhatsApp runs when the
// line can send a template, and reaches the person as that template. The text the agent writes
// is not sent, since WhatsApp delivers none past its 24-hour window.

// orderVariables fill confirmationTemplate's three body variables.
var orderVariables = map[string]string{"1": "Kanat", "2": "1234", "3": "tomorrow"}

// templateTask connects a line with waba, when not empty, whose binding lists templates, has
// person write on it and schedule a task there, and returns the task and its thread channel.
func (s *WhatsAppChannelSuite) templateTask(waba, person string, templates ...store.WhatsAppTemplate) (store.ScheduledTask, string) {
	unit := s.templateLine(waba, templates...)
	if waba != "" {
		s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	}
	s.schedulingOn(&s.config)
	s.planTool("schedule_task", stretchInTwoHours)
	channel := s.templateTurn(unit, person, 1)
	return s.customersTasks(1)[0], channel
}

// pastTheWindow has the person of channel last write 25 hours ago, a day and an hour, past
// WhatsApp's 24-hour window.
func (s *WhatsAppChannelSuite) pastTheWindow(channel string) {
	_, err := s.store.GlobalDB().ExecContext(context.Background(),
		"UPDATE channel_threads SET last_inbound_at = now() - interval '25 hours' WHERE channel_id = ?", channel)
	s.Require().NoError(err)
}

// The agent is told the window is closed, sends the template, and the run is delivered on
// WhatsApp. Its text is not sent. Defect caught: a line with templates refused before the turn as
// before this, or its text sent to Meta, which refuses it with 131047.
func (s *WhatsAppChannelSuite) TestATaskPastTheWindowReachesThePersonAsATemplate() {
	waba, person := s.digits(), "16505551234"
	task, channel := s.templateTask(waba, person, confirmationTemplate)
	s.pastTheWindow(channel)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))

	_, deliveredTo, err := s.deliverTask(task)

	s.Require().NoError(err)
	s.Equal("whatsapp", deliveredTo)
	sent := s.templatesSent()
	s.Require().Len(sent, 1)
	s.Equal("+"+person, sent[0].to)
	s.toldTheModel("WhatsApp will not deliver the text you write now. Only a template you send with send_whatsapp_template reaches them.")
	s.Never(func() bool { return len(s.meta.sent()) > 2 }, dropped, 20*time.Millisecond,
		"the reply to the schedule and the template, and not the turn's text")
	s.NotContains(s.logged.String(), unsentAfterTemplate, "a text the window keeps back is no failure")
}

// An attempt tried again after one whose turn sent the template reads that back, and is delivered
// with no new turn and no second template. Defect caught: a retry that runs nothing and fails with
// outside_window, though the person got the template.
func (s *WhatsAppChannelSuite) TestARetriedTaskReadsBackTheTemplateItsTurnSent() {
	waba := s.digits()
	task, channel := s.templateTask(waba, "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	run, deliveredTo, err := s.deliverTask(task)
	s.Require().NoError(err)
	s.Require().Equal("whatsapp", deliveredTo)
	turns := s.scheduledTurns()

	deliveredTo, err = s.deliverRun(task, run)

	s.Require().NoError(err)
	s.Equal("whatsapp", deliveredTo)
	s.Equal(turns, s.scheduledTurns(), "no turn ran again")
	s.Len(s.templatesSent(), 1)
}

// A turn that sends the template and writes nothing else is delivered too. Defect caught: the run
// failing with no_reply because the agent wrote no text.
func (s *WhatsAppChannelSuite) TestATaskPastTheWindowWhoseTurnOnlySendsTheTemplateIsDelivered() {
	waba := s.digits()
	task, channel := s.templateTask(waba, "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.schedulingScript.saySilently()

	_, deliveredTo, err := s.deliverTask(task)

	s.Require().NoError(err)
	s.Equal("whatsapp", deliveredTo)
	s.Len(s.templatesSent(), 1)
}

// A scheduled turn past the window that asks for the template twice sends it once and is
// delivered. Defects caught: both templates sent, or the refused second call failing the run,
// though the person got the template.
func (s *WhatsAppChannelSuite) TestATaskWhoseTurnAsksForTwoTemplatesSendsOneAndIsDelivered() {
	waba := s.digits()
	task, channel := s.templateTask(waba, "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.schedulingScript.planRound(llm.ToolCall{ID: store.NewID(), Name: "send_whatsapp_template",
		Arguments: orderCall(map[string]string{"1": "Sam", "2": "5678", "3": "today"})})

	_, deliveredTo, err := s.deliverTask(task)

	s.Require().NoError(err)
	s.Equal("whatsapp", deliveredTo)
	s.Len(s.templatesSent(), 1)
	s.toldTheModel(anotherTemplate)
}

// A turn past the window that sends no template reaches nobody: its text is not sent, and the run
// fails with outside_window for good. Defect caught: the text sent to Meta, or the run recorded
// delivered.
func (s *WhatsAppChannelSuite) TestATaskPastTheWindowWhoseTurnSendsNoTemplateFails() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)

	_, _, err := s.deliverTask(task)

	s.failedAs(err, scheduling.ReasonOutsideWindow, true)
	s.Equal(1, s.scheduledTurns(), "the turn ran")
	s.Never(func() bool { return len(s.meta.sent()) > 1 }, dropped, 20*time.Millisecond)
}

// A template the turn asked for that the bridge did not send, here for a variable left out, does
// not deliver the run. Defect caught: the conversation told of a template before it went out, so a
// refused one records the run delivered.
func (s *WhatsAppChannelSuite) TestARefusedTemplateDoesNotDeliverTheRun() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.planTool("send_whatsapp_template", orderCall(map[string]string{"1": "Kanat", "2": "1234"}))

	_, _, err := s.deliverTask(task)

	s.failedAs(err, scheduling.ReasonOutsideWindow, true)
	s.Equal(1, s.scheduledTurns(), "the turn ran")
	s.Empty(s.templatesSent())
}

// A template whose answer from Meta was lost does not deliver the run, since the person may not
// have got it. Defect caught: the unknown outcome recorded as a template sent, so the run is
// delivered.
func (s *WhatsAppChannelSuite) TestATemplateWhoseAnswerWasLostDoesNotDeliverTheRun() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.loseTheNextAnswer()
	s.planTool("send_whatsapp_template", orderCall(orderVariables))

	_, _, err := s.deliverTask(task)

	s.failedAs(err, scheduling.ReasonOutsideWindow, true)
	s.Len(s.templatesSent(), 1)
}

// The control: a line whose binding lists templates, but whose connection names no waba_id, is
// refused before the turn as on the base (258cf0799), as is a line whose binding lists none
// (TestAWhatsAppThreadTaskPastTheWindowIsNotSent).
func (s *WhatsAppChannelSuite) TestATaskPastTheWindowOnALineWithoutAWABAIsRefusedBeforeTheTurn() {
	task, channel := s.templateTask("", "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)

	_, _, err := s.deliverTask(task)

	s.failedAs(err, scheduling.ReasonOutsideWindow, true)
	s.Zero(s.scheduledTurns())
}

// A session the backend keeps open on the thread is not offered send_whatsapp_template, so a
// task past the window would run there with no way to reach the person. It is refused before the
// turn, as a line without templates is. Defect caught: a paid turn that ends in outside_window.
func (s *WhatsAppChannelSuite) TestATaskPastTheWindowInASessionTheBackendKeepsIsRefusedBeforeTheTurn() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.serverClient.createSession(CreateSessionRequest{Agent: &s.config.Name, AgentId: &channel})
	before := s.scheduledTurns()

	_, _, err := s.deliverTask(task)

	s.failedAs(err, scheduling.ReasonOutsideWindow, true)
	s.Equal(before, s.scheduledTurns(), "no turn ran")
	s.Never(func() bool { return len(s.meta.sent()) > 1 }, dropped, 20*time.Millisecond, "only the reply to the schedule went out")
}

// A person who opted out is refused before the turn past the window too, on a line that can send
// templates. Defect caught: the window checked before the opt-out, so a turn is paid for that may
// send nothing.
func (s *WhatsAppChannelSuite) TestAnOptedOutPersonPastTheWindowRunsNoTurn() {
	person := "16505551234"
	task, channel := s.templateTask(s.digits(), person, confirmationTemplate)
	s.pastTheWindow(channel)
	s.Require().NoError(s.store.OptOuts.Insert(context.Background(), &store.OptOut{
		CustomerID: s.customerID(), Recipient: "+" + person, Channel: "whatsapp", Source: "api",
	}))
	s.planTool("send_whatsapp_template", orderCall(orderVariables))

	_, _, err := s.deliverTask(task)

	s.failedAs(err, scheduling.ReasonUnreachable, true)
	s.Zero(s.scheduledTurns(), "no turn ran")
	s.Empty(s.templatesSent())
}

// The control inside the window: a task on a line with templates sends the agent's text, and the
// turn is not told the window is closed.
func (s *WhatsAppChannelSuite) TestATaskInsideTheWindowOnALineWithTemplatesSendsItsText() {
	task, _ := s.templateTask(s.digits(), "16505551234", confirmationTemplate)

	_, deliveredTo, err := s.deliverTask(task)

	s.Require().NoError(err)
	s.Equal("whatsapp", deliveredTo)
	s.Equal("Done.", s.took(2)[1].text)
	s.False(s.heardAny("WhatsApp will not deliver"))
}

// unsentAfterTemplate is the warning for a scheduled turn whose template went out and whose
// text the line refused.
const unsentAfterTemplate = "a scheduled task's template went out, but its reply could not be sent"

// Inside the window a turn may send a template and text. When Meta refuses the text, the run is
// still delivered, since the template reached the person, and the refusal is logged. Defect caught:
// the refusal dropped with no trace, or logged with the error's text, which for a refusal for money
// can name an API key.
func (s *WhatsAppChannelSuite) TestATemplateThatWentOutWithATextMetaRefusedIsDeliveredAndLogged() {
	task, _ := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.meta.mu.Lock()
	s.meta.textRefusal = &metaRefusal{status: http.StatusBadRequest, body: `{"error": {"message": "synthetic refusal", "code": 100}}`}
	s.meta.mu.Unlock()

	_, deliveredTo, err := s.deliverTask(task)

	s.Require().NoError(err)
	s.Equal("whatsapp", deliveredTo)
	s.Len(s.templatesSent(), 1)
	s.Contains(s.logged.String(), unsentAfterTemplate)
	s.Regexp(`could not be sent" task=\S+ run=\S+ reason=delivery_failed(\s|$)`, s.logged.String())
}

// A reply past the window, such as one in a session a caller keeps open on the thread, is not sent
// and logs no failure, on the inline path and the task path. Defect caught: free text sent to Meta
// past the window, or a 131047 logged as an error on every such reply.
func (s *WhatsAppChannelSuite) TestAReplyPastTheWindowIsNotSent() {
	unit := s.templateLine(s.digits())
	channel := s.templateTurn(unit, "16505551234", 1)
	s.pastTheWindow(channel)
	bridge := s.bridge.(*channelbridge.Bridge)
	reply := func() conversation.FinishedReply {
		return conversation.FinishedReply{Customer: s.customerID(), CID: chatlog.ChannelType + ":" + channel,
			MessageID: store.NewID(), Text: "Are you still there?"}
	}

	logged := len(s.logged.String())
	bridge.Reply(reply())
	s.Require().Eventually(func() bool { return bridge.Replying() == 0 }, settleFor, 10*time.Millisecond)
	err := bridge.SendAsyncReply(context.Background(), reply())
	sendErr := bridge.Send(reply())

	s.NoError(err, "a task that only repeats it is not run again")
	s.True(errors.Is(sendErr, channelbridge.ErrOutsideWindow), "%v", sendErr)
	s.Len(s.meta.sent(), 1)
	s.NotContains(s.logged.String()[logged:], "could not send a reply to its external thread")
}
