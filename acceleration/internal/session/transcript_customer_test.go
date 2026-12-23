//go:build integration

package session

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/chatlog"
	persistent "github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

// chatlogTranscripts writes each session's transcript as the router does, into the suite's Chat.
func (s *EpisodeReadingSuite) chatlogTranscripts() {
	s.manager.options.Transcript = func(_ context.Context, spec Spec, stream streamapp.Bound, logger *slog.Logger) (Transcript, error) {
		channelType, channel := spec.ConversationChannel()
		return chatlog.New(chatlog.Options{
			AgentID: spec.AgentID, Channel: channel, ChannelType: channelType, Opened: spec.PersistConversation,
			CustomerID: spec.CustomerID, Team: spec.ChannelTeam, Agent: chatlog.User{ID: spec.UserID, Name: spec.UserName},
			Client: stream.Client, Logger: logger,
		})
	}
}

// callAs starts a call of customer under agentID with the episode cards on, and ends it with the test.
func (s *EpisodeReadingSuite) callAs(customer string, kind auth.Kind, agentID, caller string) *Session {
	call := "call-" + uuid.NewString()
	s.chat.PutCall("agent", call, caller)
	created, err := s.manager.Create(s.ctx, Spec{Origin: OriginOf(false, kind),
		CustomerID: customer, ConfigID: s.configID, AgentName: "Athena", EpisodeCards: true, CallID: call, AgentID: agentID,
		CallerKind: kind, UserID: "agent-user",
		LLMTarget: "en-low-latency", STTTarget: "en-low-latency", TTSTarget: "en-low-latency", Instructions: "be brief",
	})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _, _ = s.manager.Close(created.ID(), OwnerOf(created.Spec())) })
	return created
}

// answered asks the session something and waits for its answer to be stored, if it is.
func (s *EpisodeReadingSuite) answered(created *Session) {
	_, err := created.Ask(s.ctx, "is my invoice reissuable?")
	s.Require().NoError(err)
}

// A thread channel's id is not a secret the other customer lacks: another customer of the same
// Stream app that names it as its agent id has its call run, and writes nothing into the channel.
func (s *EpisodeReadingSuite) TestAnotherCustomersCallUnderAThreadChannelWritesNothingThere() {
	s.chatlogTranscripts()
	thread := s.linkThread()
	s.channel(thread, "slack-author")
	other := "other-" + uuid.NewString()

	created := s.callAs(other, auth.KindServer, thread, "sip-+15550100100")
	s.answered(created)

	s.Nil(created.transcript, "the transcript is not open")
	s.Empty(s.chat.Messages(thread))
	s.Empty(created.transcribedInto, "the call has no channel for an episode card to name")
	s.Never(func() bool { return len(s.callEpisodes(created.ID())) > 0 }, 300*time.Millisecond, 20*time.Millisecond)
	kept, _ := s.chat.Channel("agent:" + thread)
	s.Equal(s.customerID, kept["custom"].(map[string]any)[persistent.CustomerField])
}

func (s *EpisodeReadingSuite) TestAnotherCustomersDeviceCallUnderAThreadChannelWritesNothingThere() {
	s.chatlogTranscripts()
	thread := s.linkThread()
	s.channel(thread, "slack-author")
	other := "other-" + uuid.NewString()

	created := s.callAs(other, auth.KindAuthenticated, thread, "sip-+15550100100")
	s.answered(created)

	s.Nil(created.transcript)
	s.Empty(s.chat.Messages(thread))
	s.Empty(created.transcribedInto)
}

// The customer's own backend keeps writing into its own thread channel and naming it in the card.
func (s *EpisodeReadingSuite) TestTheThreadsCustomerStillWritesItsCallsTranscriptThere() {
	s.chatlogTranscripts()
	thread := s.linkThread()
	s.channel(thread, "slack-author")

	created := s.callAs(s.customerID, auth.KindServer, thread, "sip-+15550100188")
	s.answered(created)

	s.NotNil(created.transcript)
	s.Equal("agent:"+thread, created.transcribedInto)
	s.Require().Eventually(func() bool { return len(s.chat.Messages(thread)) > 0 }, settleFor, 10*time.Millisecond)
	s.Require().Eventually(func() bool { return len(s.callEpisodes(created.ID())) == 1 }, settleFor, 10*time.Millisecond)
}

// Another customer's agent channel that is no thread's is protected the same way: the rule is on
// the channel.
func (s *EpisodeReadingSuite) TestAnotherCustomersCallUnderAnyStampedChannelWritesNothingThere() {
	s.chatlogTranscripts()
	front := "front-desk-" + uuid.NewString()
	s.channel(front, "agent-user")

	created := s.callAs("other-"+uuid.NewString(), auth.KindServer, front, "sip-+15550100100")
	s.answered(created)

	s.Nil(created.transcript)
	s.Empty(s.chat.Messages(front))
}

// A channel that does not exist yet is made and stamped for the customer who names it, and an
// unstamped one, made before channels were stamped, is written as it was.
func (s *EpisodeReadingSuite) TestACallUnderANewOrAnUnstampedChannelIsWritten() {
	s.chatlogTranscripts()
	fresh := "front-desk-" + uuid.NewString()
	old := "front-desk-" + uuid.NewString()
	s.channel(old, "agent-user")
	s.chat.ForgetCustom("agent:"+old, "support_customer_id")

	for _, id := range []string{fresh, old} {
		created := s.callAs(s.customerID, auth.KindServer, id, "sip-+15550100100")
		s.answered(created)
		s.Require().Eventually(func() bool { return len(s.chat.Messages(id)) > 0 }, settleFor, 10*time.Millisecond, id)
	}
	made, _ := s.chat.Channel("agent:" + fresh)
	s.Equal(s.customerID, made["custom"].(map[string]any)[persistent.CustomerField])
}

// textThenVoice starts a session in writing under agentID, as customer, and moves it onto its call.
func (s *EpisodeReadingSuite) textThenVoice(customer string, kind auth.Kind, agentID string, persist bool) *Session {
	created, err := s.manager.Create(s.ctx, Spec{Origin: OriginOf(false, kind),
		CustomerID: customer, ConfigID: s.configID, AgentName: "Athena", AgentID: agentID,
		Text: true, PersistConversation: persist, CallerKind: kind, UserID: "agent-user",
		LLMTarget: "en-low-latency", STTTarget: "en-low-latency", TTSTarget: "en-low-latency", Instructions: "be brief",
	})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _, _ = s.manager.Close(created.ID(), OwnerOf(created.Spec())) })
	s.Require().NoError(created.StartVoice(s.ctx, Call{}))
	return created
}

// A session in writing opens its transcript only when it moves onto a call, and that goes through
// the same check.
func (s *EpisodeReadingSuite) TestAnotherCustomersSessionMovedOntoACallWritesNothingIntoAThreadChannel() {
	s.chatlogTranscripts()
	thread := s.linkThread()
	s.channel(thread, "slack-author")
	other := "other-" + uuid.NewString()

	for _, persist := range []bool{false, true} {
		created := s.textThenVoice(other, auth.KindServer, thread, persist)
		s.answered(created)
	}

	s.Empty(s.chat.Messages(thread))
}

func (s *EpisodeReadingSuite) TestTheThreadsCustomersSessionMovedOntoACallStillWritesIntoItsChannel() {
	s.chatlogTranscripts()
	thread := s.linkThread()
	s.channel(thread, "slack-author")

	created := s.textThenVoice(s.customerID, auth.KindServer, thread, false)
	s.answered(created)

	s.Require().Eventually(func() bool { return len(s.chat.Messages(thread)) > 0 }, settleFor, 10*time.Millisecond)
}

// A transcript that fails to open for another reason leaves the card as it was: it names the
// channel the transcript would have gone into.
func (s *EpisodeReadingSuite) TestACallWhoseTranscriptCannotBeOpenedStillNamesItsChannelInTheCard() {
	s.manager.options.Transcript = func(context.Context, Spec, streamapp.Bound, *slog.Logger) (Transcript, error) {
		return failingTranscript{}, nil
	}
	thread := s.linkThread()
	s.channel(thread, "slack-author")

	created := s.callAs(s.customerID, auth.KindServer, thread, "sip-+15550100188")

	s.Equal("agent:"+thread, created.transcribedInto)
	s.Require().Eventually(func() bool { return s.callEpisodes(created.ID())[created.ID()] == "agent:"+thread }, settleFor, 10*time.Millisecond)
}

// failingTranscript is a transcript that cannot start for a reason of its own.
type failingTranscript struct{ Transcript }

func (failingTranscript) Start(context.Context) error { return errors.New("stream is down") }
func (failingTranscript) Close()                      {}
