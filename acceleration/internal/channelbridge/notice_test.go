//go:build integration

package channelbridge

import (
	"fmt"
	"time"

	bridgetasks "github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

// windowTimer is a bridge whose window timers go to a manual task runner, whose worker is
// started, and the runner.
func (s *InboundSuite) windowTimer() (*Bridge, *taskstest.Runner) {
	runner := taskstest.New(s.T(), taskstest.Manual())
	bridge := s.newBridge(&Options{Tasks: tasks.NewManager(runner)})
	bridgetasks.Register(runner.Registry(), bridgetasks.Deps{Windows: bridge})
	bridge.Start(s.ctx, nil)
	return bridge, runner
}

// A person's WhatsApp message, once written, schedules the end of the thread's window at 24
// hours after it, under an id of the thread and that end. Defect caught: no timer, so no
// «window closed» notice ever.
func (s *InboundSuite) TestAWrittenWhatsAppMessageSchedulesTheEndOfItsWindow() {
	thread := s.thread("whatsapp")
	s.queue(thread, "m-1", "hello", nil)

	_, runner := s.windowTimer()

	s.Require().Eventually(func() bool { return s.row(thread, "m-1").State == store.ChannelInboundDone }, 5*time.Second, 10*time.Millisecond)
	s.Equal(1, runner.PendingCount())
	runner.Advance(whatsAppWindow - time.Minute)
	_, ran := runner.RunNext(s.ctx)
	s.False(ran, "not before the window's end")
	linked, err := s.store.ChannelThreads.Get(s.ctx, thread.ChannelID)
	s.Require().NoError(err)
	runner.Advance(2 * time.Minute)
	record, ran := runner.RunNext(s.ctx)
	s.Require().True(ran)
	s.Equal(fmt.Sprintf("channelbridge:window_close:%s:%d", thread.ChannelID, linked.LastInboundAt.Add(whatsAppWindow).Unix()), record.ID)
}

// A Slack message has no window, so nothing is scheduled.
func (s *InboundSuite) TestAMessageOnALineWithNoWindowSchedulesNothing() {
	thread := s.thread("slack_bot")
	s.queue(thread, "1793125611.816139", "hello", nil)

	_, runner := s.windowTimer()

	s.Require().Eventually(func() bool { return s.row(thread, "1793125611.816139").State == store.ChannelInboundDone }, 5*time.Second, 10*time.Millisecond)
	s.Equal(0, runner.PendingCount())
}

// The person wrote again after the timer was set, as a voice note the worker never writes
// does (markInbound): the timer finds the window open, announces nothing, and is set again at
// the new end. Defect caught: «window closed» posted while the person can still be reached.
func (s *InboundSuite) TestATimerWhoseWindowALaterMessageMovedIsSetAgain() {
	thread := s.thread("whatsapp")
	s.queue(thread, "m-1", "hello", nil)
	bridge, runner := s.windowTimer()
	s.Require().Eventually(func() bool { return s.row(thread, "m-1").State == store.ChannelInboundDone }, 5*time.Second, 10*time.Millisecond)
	_, err := s.store.GlobalDB().ExecContext(s.ctx, "UPDATE channel_threads SET last_inbound_at = now() + interval '1 hour' WHERE channel_id = ?", thread.ChannelID)
	s.Require().NoError(err)

	runner.Advance(whatsAppWindow + time.Minute)
	record, ran := runner.RunNext(s.ctx)

	s.Require().True(ran)
	s.Require().NoError(record.Err)
	s.Equal(1, runner.PendingCount(), "the timer is set at the new end")
	s.Empty(s.systemMessages(thread.ChannelID))
	s.NoError(bridge.CloseWindow(s.ctx, "thread-gone"), "a thread erased since the timer was set is no failure")
}

// systemMessages are the notices stored in a channel.
func (s *InboundSuite) systemMessages(channelID string) []map[string]any {
	var found []map[string]any
	for _, message := range s.chat.Stored(channelID) {
		if message["type"] == "system" {
			found = append(found, message)
		}
	}
	return found
}
