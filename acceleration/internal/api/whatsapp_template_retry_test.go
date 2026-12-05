//go:build integration

package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/dispatch"
	"github.com/GetStream/Vision-Agents/acceleration/internal/scheduling"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// A scheduled turn past WhatsApp's window that was cut off after it sent a template, or while the
// send's outcome was unknown, is not run again: Meta bills every template, and the person has it or
// may have it.

// templateNode is a router with a conversation service of its own, as another process of the
// deployment has: it holds nothing of what the suite's router holds, and reads a thread's
// conversation back from Chat. It sends templates and replies through the suite's channel bridge.
// It returns the router and its conversations, which a test closes as a router that dies does.
func (s *WhatsAppChannelSuite) templateNode() (*Server, *conversation.Service) {
	bridge, built := s.bridge.(*channelbridge.Bridge)
	s.Require().True(built)
	held := s.conversations
	own := conversation.NewForChats(conversation.StreamApps(s.stream))
	s.T().Cleanup(own.Close)
	own.OnFinishedReply(bridge.Reply)
	s.conversations = own
	_, server, sessions := s.otherNodeHolding(nil, s.sealer, slog.New(slog.DiscardHandler),
		func(options *Options) { options.ChannelBridge = bridge })
	s.conversations = held
	sessions.SetWhatsAppTemplates(bridge)
	return server, own
}

// asks counts every request the test's scheduling models were sent, each round of a turn included.
func (s *WhatsAppChannelSuite) asks() int {
	s.scheduledMu.Lock()
	defer s.scheduledMu.Unlock()
	asked := 0
	for _, model := range s.scheduled {
		model.mu.Lock()
		asked += len(model.asked)
		model.mu.Unlock()
	}
	return asked
}

// dyingAttempt is the first attempt at run on its own router, stopped as a router that dies is,
// with nothing more written to Chat, once Meta has the template: after Meta answered when answered
// is true, and while the send waits for Meta's answer otherwise. Every turn's later rounds wait, so
// the reply is still being written when the router dies.
func (s *WhatsAppChannelSuite) dyingAttempt(task store.ScheduledTask, run store.ScheduledTaskRun, answered bool) {
	node, conversations := s.templateNode()
	releaseMeta := s.holdTemplates()
	releaseRounds := s.schedulingScript.holdTexted()
	defer releaseRounds()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_, _, _ = node.DeliverScheduledTask(ctx, store.ClaimedScheduledTask{Task: task, Run: run})
	}()
	s.Require().Eventually(func() bool { return len(s.templatesSent()) == 1 }, deliveryWait, 10*time.Millisecond,
		"the template was never sent")
	if answered {
		asked := s.asks()
		releaseMeta()
		s.Require().Eventually(func() bool { return s.asks() > asked }, deliveryWait, 10*time.Millisecond,
			"the round after the template never started")
	}
	// From here the router is dead: nothing it would still write reaches Chat. A message is written
	// with a partial update, which is a PUT.
	s.chat.Fail(http.MethodPut, "")
	conversations.Close()
	releaseMeta()
	cancel()
	select {
	case <-stopped:
	case <-time.After(deliveryWait):
		s.FailNow("the dying attempt never ended")
	}
	s.chat.Heal(http.MethodPut, "")
}

// The router dies after Meta took the template and before the turn's reply ended. Another router
// takes the run over, reads the reply back as interrupted with the template sent, and the run is
// delivered with no second turn and no second template. Defect caught: the mark kept in memory
// until the reply ends, and a rerun of an interrupted turn, so Meta bills a second template.
func (s *WhatsAppChannelSuite) TestATaskWhoseRouterDiedAfterItsTemplateWentOutIsDeliveredWithoutASecond() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	// The first turn sends the template, and a turn run again would send it again.
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	run := s.manualRun(task)
	s.dyingAttempt(task, run, true)
	turns := s.scheduledTurns()
	retrying, _ := s.templateNode()

	deliveredTo, _, err := retrying.DeliverScheduledTask(context.Background(), store.ClaimedScheduledTask{Task: task, Run: run})

	s.Require().NoError(err)
	s.Equal("whatsapp", deliveredTo)
	s.Equal(turns, s.scheduledTurns(), "no turn ran again")
	s.Len(s.templatesSent(), 1)
}

// The router dies while Meta takes the template, before any answer. The run another router takes
// over ends outside_window for good, with no second turn, since Meta may have sent and billed it.
// Defect caught: a send in flight leaving no trace, so the rerun sends a second template.
func (s *WhatsAppChannelSuite) TestATaskWhoseRouterDiedWhileItsTemplateWasSentIsNotRunAgain() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	run := s.manualRun(task)
	s.dyingAttempt(task, run, false)
	turns := s.scheduledTurns()
	retrying, _ := s.templateNode()

	_, _, err := retrying.DeliverScheduledTask(context.Background(), store.ClaimedScheduledTask{Task: task, Run: run})

	s.failedAs(err, scheduling.ReasonOutsideWindow, true)
	s.Equal(turns, s.scheduledTurns(), "no turn ran again")
	s.Len(s.templatesSent(), 1)
}

// The delivery stops waiting for the turn after a send whose answer Meta lost, and closes the
// session, which cancels the reply. The retry ends outside_window for good with no second turn.
// Defect caught: the cancelled reply run again under its rerun id, which sends a second template.
func (s *WhatsAppChannelSuite) TestATaskWhoseDeliveryStoppedWaitingAfterALostAnswerIsNotRunAgain() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	window := s.router.replyWindow
	s.router.replyWindow = time.Second
	s.T().Cleanup(func() { s.router.replyWindow = window })
	s.loseTheNextAnswer()
	releaseRounds := s.schedulingScript.holdTexted()
	run, _, err := s.deliverTask(task)
	releaseRounds()
	s.failedAs(err, scheduling.ReasonNoReply, false)
	turns := s.scheduledTurns()

	_, err = s.deliverRun(task, run)

	s.failedAs(err, scheduling.ReasonOutsideWindow, true)
	s.Equal(turns, s.scheduledTurns(), "no turn ran again")
	s.Len(s.templatesSent(), 1)
}

// A turn whose reply failed after a send whose answer Meta lost is not run again either: the retry
// ends outside_window for good. Defect caught: a failed reply read back as reply_failed on every
// retry until the run fails as delivery_failed, though Meta may have sent the template.
func (s *WhatsAppChannelSuite) TestATaskWhoseReplyFailedAfterALostAnswerIsNotRunAgain() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.loseTheNextAnswer()
	s.schedulingScript.failRounds(1)
	run, _, err := s.deliverTask(task)
	s.failedAs(err, scheduling.ReasonReplyFailed, false)
	turns := s.scheduledTurns()

	_, err = s.deliverRun(task, run)

	s.failedAs(err, scheduling.ReasonOutsideWindow, true)
	s.Equal(turns, s.scheduledTurns(), "no turn ran again")
	s.Len(s.templatesSent(), 1)
}

// A template whose mark Stream does not take is not sent, and the model is told the tool failed.
// Defect caught: a template sent with no mark in Stream, which a router that dies then leaves for a
// retry to send a second time.
func (s *WhatsAppChannelSuite) TestATemplateWhoseMarkStreamRefusesIsNotSent() {
	waba := s.digits()
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	// A partial update of a message is a PUT, and the mark is one.
	s.chat.Fail(http.MethodPut, "")
	s.T().Cleanup(func() { s.chat.Heal(http.MethodPut, "") })

	s.Require().Equal(http.StatusOK, s.deliver(s.received(unit, "16505551234", "Please confirm my order")))

	s.Require().Eventually(func() bool { return s.heardAny("the tool failed") }, deliveryWait, 20*time.Millisecond,
		"the model was never told the tool failed")
	s.Empty(s.templatesSent())
}

// hostsTemplateTool has the config's worker host a tool called send_whatsapp_template, which a tool
// group of the config names, and returns the worker's socket.
func (s *WhatsAppChannelSuite) hostsTemplateTool() *websocket.Conn {
	s.config.ToolGroups = []store.ToolGroup{{Name: "templates", Tools: []string{"send_whatsapp_template"}}}
	s.Require().NoError(s.store.AgentConfigs.Update(context.Background(), &s.config))
	s.manager.HostTools(s.dispatch)
	s.T().Cleanup(func() { s.manager.HostTools(nil) })
	worker := s.serverClient.opens("/v1/dispatch")
	s.await(worker, "ready")
	s.Require().NoError(s.dispatch.Host(s.dispatch.Workers(s.customerID())[0], s.config.Name,
		[]dispatch.Tool{{Name: "send_whatsapp_template", Description: "Sends the person a WhatsApp template."}}, time.Minute))
	return worker
}

// A tool called send_whatsapp_template that the config's worker hosts is the one the model calls in
// a session the router opens on the thread, and the router sends nothing. Defect caught: the router's
// tool offered beside it, whose runner takes the call and sends a template the caller did not.
func (s *WhatsAppChannelSuite) TestAWorkersToolOfTheSameNameIsTheOneCalled() {
	waba := s.digits()
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	worker := s.hostsTemplateTool()
	s.planTool("send_whatsapp_template", orderCall(orderVariables))

	s.Require().Equal(http.StatusOK, s.deliver(s.received(unit, "16505551234", "Please confirm my order")))

	call := s.await(worker, "tool_call")
	s.Equal("send_whatsapp_template", call["name"])
	s.Require().NoError(worker.WriteJSON(map[string]any{"type": "tool_result", "id": call["id"], "output": "sent"}))
	s.took(1)
	s.Empty(s.templatesSent())
}

// Past the window, a session the delivery opens without the router's tool for a reason another
// attempt keeps, here a worker's tool of the same name, ends the run outside_window for good with no
// turn. Defect caught: every session without the tool read as a failed lookup, so the run is tried
// again until its attempts run out and fails as delivery_failed.
func (s *WhatsAppChannelSuite) TestATaskPastTheWindowWhoseSessionHasAWorkersToolOfTheSameNameFailsForGood() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.hostsTemplateTool()
	before := s.scheduledTurns()

	_, _, err := s.deliverTask(task)

	s.failedAs(err, scheduling.ReasonOutsideWindow, true)
	s.Equal(before, s.scheduledTurns(), "no turn ran")
	s.Empty(s.templatesSent())
}

// The backend removes the line's templates from the config's binding while a task waits for the
// thread's turn. The session opened after the wait reads the config as it is then, so the task
// sends no template and runs no turn. Defect caught: the config read before the wait opening the
// session, so a template the binding no longer lists is sent.
func (s *WhatsAppChannelSuite) TestATemplateRemovedWhileTheTaskWaitsForTheThreadIsNotSent() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	taken, err := s.takeThreadTurn(channel, "another-router")
	s.Require().NoError(err)
	s.Require().True(taken)
	run := s.manualRun(task)
	done := make(chan error, 1)
	go func() {
		_, err := s.deliverRun(task, run)
		done <- err
	}()
	s.Never(func() bool { return s.scheduledTurns() > 0 }, dropped, 20*time.Millisecond, "the task ran in another router's turn")

	s.config.Connectors[0].Templates = nil
	s.Require().NoError(s.store.AgentConfigs.Update(context.Background(), &s.config))
	s.releaseThreadTurn(channel, "another-router")

	select {
	case err = <-done:
		s.Require().Error(err)
	case <-time.After(deliveryWait):
		s.FailNow("the delivery never ended")
	}
	s.Empty(s.templatesSent(), "a template the config no longer lists was sent")
	s.Zero(s.scheduledTurns(), "a turn ran that could reach nobody")
}

// Past the window, a session the delivery finds running on the thread ends the run outside_window
// for good when it has no template tool, even when its own template lookup failed, as before the
// retry of a failed lookup: the next attempt would find the same session. Defect caught: the run
// tried again until its attempts run out and failed as delivery_failed.
func (s *WhatsAppChannelSuite) TestATaskPastTheWindowInARunningSessionWhoseTemplateLookupFailedFailsForGood() {
	task, channel := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.pastTheWindow(channel)
	thread, err := s.store.ChannelThreads.Get(context.Background(), channel)
	s.Require().NoError(err)
	run := s.manualRun(task)
	// The session's connectors read the line's connection first, and the template lookup
	// (Bridge.Templates) reads it next.
	s.failQueriesAfter("id = '"+s.config.Connectors[0].Connection.ConnectionID+"'", 1, 1)
	running, _, err := s.router.taskThreadSession(context.Background(),
		s.router.occurrenceDelivery(context.Background(), store.ClaimedScheduledTask{Task: task, Run: run}), thread)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _, _ = s.router.sessions.Close(running.ID(), session.OwnerOf(running.Spec())) })
	s.Require().True(running.TemplatesUnread(), "the session's template lookup did not fail")
	before := s.scheduledTurns()

	_, err = s.deliverRun(task, run)

	s.failedAs(err, scheduling.ReasonOutsideWindow, true)
	s.Equal(before, s.scheduledTurns(), "no turn ran")
	s.Empty(s.templatesSent())
}

// Inside the window, a turn whose router died after Meta took its template is not run again
// either: the retry counts the run delivered, with no second turn and no second template. Defect
// caught: the marks read only past the window, so the rerun sends the template a second time.
func (s *WhatsAppChannelSuite) TestATaskInsideTheWindowWhoseRouterDiedAfterItsTemplateWentOutIsDeliveredWithoutASecond() {
	task, _ := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	run := s.manualRun(task)
	s.dyingAttempt(task, run, true)
	turns := s.scheduledTurns()
	retrying, _ := s.templateNode()

	deliveredTo, _, err := retrying.DeliverScheduledTask(context.Background(), store.ClaimedScheduledTask{Task: task, Run: run})

	s.Require().NoError(err)
	s.Equal("whatsapp", deliveredTo)
	s.Equal(turns, s.scheduledTurns(), "no turn ran again")
	s.Len(s.templatesSent(), 1)
}

// Inside the window, a retry after a turn cut off while Meta took its template runs no second turn,
// and the run fails for good as reply_failed: the reply never finished, and the window is open. The
// router dies during the send, so the reply is read back cut off on every run; a session close
// sometimes stores a cancelled reply as completed. Defect caught: the run recorded as
// outside_window while the window is open, or the turn run again, which sends a second template.
func (s *WhatsAppChannelSuite) TestATaskInsideTheWindowWhoseRouterDiedWhileItsTemplateWasSentFailsAsReplyFailed() {
	task, _ := s.templateTask(s.digits(), "16505551234", confirmationTemplate)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	run := s.manualRun(task)
	s.dyingAttempt(task, run, false)
	turns := s.scheduledTurns()
	retrying, _ := s.templateNode()

	_, _, err := retrying.DeliverScheduledTask(context.Background(), store.ClaimedScheduledTask{Task: task, Run: run})

	s.failedAs(err, scheduling.ReasonReplyFailed, true)
	s.Equal(turns, s.scheduledTurns(), "no turn ran again")
	s.Len(s.templatesSent(), 1)
}
