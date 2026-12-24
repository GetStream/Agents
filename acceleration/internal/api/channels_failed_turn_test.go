//go:build integration

package api

import (
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
)

// A turn whose model failed sends the person the notice rather than nothing.
func (s *ChannelsSuite) TestATurnThatFailedTellsThePersonToTryAgain() {
	number := s.number()
	line := s.connect(number)
	s.agentOnModel(number, "", "failing/failing-model")
	writer := s.writer()

	s.Equal(http.StatusAccepted, s.deliver(line, writer, "msg-"+s.utils.uuid(), "what is open?"))

	s.Equal(conversation.FailedTurnNotice, s.answer(writer))
}
