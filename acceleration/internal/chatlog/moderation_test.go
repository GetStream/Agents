package chatlog

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	getstream "github.com/GetStream/getstream-go/v5"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation/chattest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

type ModerationSuite struct {
	suite.Suite
}

func TestModerationSuite(t *testing.T) {
	suite.Run(t, new(ModerationSuite))
}

func (s *ModerationSuite) newLog(moderation bool) (*Log, *chattest.Server) {
	chat := chattest.NewServer(s.T())
	log, err := New(Options{
		AgentID:    "voice-agent-1",
		Agent:      User{ID: "vision-agent", Name: "Vision Agent"},
		Client:     chat.Client,
		Moderation: moderation,
		Logger:     slog.New(slog.DiscardHandler),
	})
	s.Require().NoError(err)
	s.Require().NoError(log.Start(context.Background()))
	return log, chat
}

func (s *ModerationSuite) TestDisabledModerationNeverSendsForceModeration() {
	log, chat := s.newLog(false)
	log.Publish(agent.Heard{Participant: stt.Participant{UserID: "u1", Name: "User"}, Text: "hello", LineID: "line-1"})
	log.Publish(agent.Responded{TurnID: "t1", Text: "hi there"})
	log.Publish(agent.Spoke{TurnID: "t1"})
	log.Close()

	for _, req := range chat.Requests(chat.Key) {
		s.False(req.ForceModeration, "unexpected force_moderation on %s %s", req.Method, req.Path)
	}
}

func (s *ModerationSuite) TestEnabledModerationSendsForceModerationOnSettledUserAndFinishedAgentLinesOnly() {
	log, chat := s.newLog(true)
	// Stream user speech (hearing -> heard) and agent reply (delta -> tick -> responded -> spoke).
	log.Publish(agent.Heard{Participant: stt.Participant{UserID: "u1", Name: "User"}, Text: "settled user speech", LineID: "line-1"})
	log.Publish(agent.ResponseDelta{TurnID: "t1", Text: "partial "})
	s.Require().Eventually(func() bool {
		for _, req := range chat.Requests(chat.Key) {
			if req.Method == http.MethodPost && strings.HasSuffix(req.Path, "/message") && req.Text == "partial " {
				return true
			}
		}
		return false
	}, 5*time.Second, 10*time.Millisecond)

	log.Publish(agent.ResponseDelta{TurnID: "t1", Text: "finished reply"})
	log.Publish(agent.Responded{TurnID: "t1", Text: "partial finished reply"})
	log.Publish(agent.Spoke{TurnID: "t1"})
	log.Close()

	var sawUserSend, userForce bool
	var sawPartialCreate, partialForce bool
	var sawFinalUpdate, finalForce bool
	for _, req := range chat.Requests(chat.Key) {
		switch {
		case req.Method == http.MethodPost && strings.HasSuffix(req.Path, "/message") && req.Text == "settled user speech":
			sawUserSend = true
			userForce = req.ForceModeration
		case req.Method == http.MethodPost && strings.HasSuffix(req.Path, "/message") && req.Text == "partial ":
			sawPartialCreate = true
			partialForce = req.ForceModeration
		case req.Method == http.MethodPut && strings.Contains(req.Path, "/messages/") && !strings.HasSuffix(req.Path, "/ephemeral") && req.Text == "partial finished reply":
			sawFinalUpdate = true
			finalForce = req.ForceModeration
		}
	}
	s.True(sawUserSend)
	s.True(userForce, "settled user speech must set force_moderation: true")
	s.True(sawPartialCreate)
	s.False(partialForce, "streaming partial create must not set force_moderation")
	s.True(sawFinalUpdate)
	s.True(finalForce, "finished spoken agent reply must set force_moderation: true")
}

func (s *ModerationSuite) TestBouncedFinishedVoiceReplySettlesPlaceholder() {
	log, chat := s.newLog(true)
	chat.SetModeration(func(text string, force bool) (string, []string) {
		if force && strings.Contains(text, "unsafe voice reply") {
			return "bounce", []string{"toxicity"}
		}
		return "keep", nil
	})

	log.Publish(agent.ResponseDelta{TurnID: "t-bounce", Text: "partial"})
	var msgID string
	s.Require().Eventually(func() bool {
		for _, id := range chat.Visible(log.ChannelID()) {
			if stored := chat.Message(id); stored != nil && stored["text"] == "partial" {
				msgID = id
				return true
			}
		}
		return false
	}, 5*time.Second, 10*time.Millisecond)

	log.Publish(agent.Responded{TurnID: "t-bounce", Text: "unsafe voice reply"})
	log.Publish(agent.Spoke{TurnID: "t-bounce"})
	log.Close()

	stored := chat.Message(msgID)
	s.Require().NotNil(stored)
	s.Equal("", stored["text"])
	custom, _ := stored["custom"].(map[string]any)
	s.Equal(false, custom[generatingField])
	s.Equal(map[string]any{"kind": "moderation"}, custom[conversation.BlockedField])
	_ = getstream.MessageResponse{}
}
