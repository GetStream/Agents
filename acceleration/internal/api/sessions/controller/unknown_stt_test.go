package controller

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sttrouter"
)

type UnknownSTTSuite struct {
	suite.Suite
}

func TestUnknownSTTSuite(t *testing.T) {
	suite.Run(t, new(UnknownSTTSuite))
}

// A deployment whose config lacks the default shortcut refuses a session that set no stt at all,
// and no field of the request can fix that.
func (s *UnknownSTTSuite) TestASessionThatSetNoSTTNamesNoField() {
	transcriber, err := sttrouter.New(sttrouter.Options{
		Config: routing.ModalityConfig{Providers: []routing.ProviderConfig{
			{Provider: "stub", Model: "live", Languages: []string{"en"}, Realtime: true},
		}},
		Registry: sttrouter.NewRegistry(), Logger: slog.New(slog.DiscardHandler),
	})
	s.Require().NoError(err)
	s.T().Cleanup(transcriber.Close)
	refused := agent.CheckSTT(transcriber, "en-low-latency")
	s.Require().Error(refused)

	_, named := UnknownSTT(payload.CreateSessionRequest{}, refused)
	_, byAgent := UnknownSTT(payload.CreateSessionRequest{Agent: new("support")}, refused)

	s.False(named, "no field set the stt")
	s.True(byAgent, "the agent's config set it")
}
