package session

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

// A retired session that ended before its retirement closed it may have had its conversation
// reopened under its id. Closing the retired one leaves the reopened one held and running.
func (s *SessionSuite) TestClosingARetiredSessionLeavesTheOneReopenedUnderItsIDAlone() {
	claims := s.holdsClaims()
	s.persists()
	retired := s.commands()
	s.Require().True(s.manager.Retire(retired))
	retired.end(TimeoutHangup)

	reopened, err := s.manager.Create(s.ctx, Spec{
		ID:                  retired.ID(),
		CustomerID:          "acme",
		Text:                true,
		PersistConversation: true,
		ConversationID:      retired.Spec().ConversationID,
		Reopened:            retired.CreatedAt(),
		LLMTarget:           "en-low-latency",
		Caller:              routing.Caller{UserID: "employee-1"},
	})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = reopened.Close() })

	_, err = s.manager.CloseRetired(retired)
	s.Require().NoError(err)

	s.Equal(Live, reopened.State())
	s.True(s.manager.Running(reopened.Spec().CustomerID, reopened.ID()), "the reopened session was taken off")
	if claims {
		address, err := s.directory.Node(s.ctx, reopened.Spec().CustomerID, reopened.ID())
		s.Require().NoError(err)
		s.Equal("node-a:1", address, "the reopened session's claim was released")
	}
}
