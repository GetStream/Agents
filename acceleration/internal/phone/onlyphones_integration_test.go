//go:build integration

package phone

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation/chattest"
)

const (
	onlyPhones     = "only phones are left in the call; ending it"
	someoneLeft    = "someone besides phones is left in the call"
	notListedAfter = "could not ask Stream who is left in the call; the call continues"
)

// The person of a transfer, as Stream names their phone, and the user session it joins with.
const (
	transferred        = "sip-+15125550124"
	transferredSession = "human-1"
)

// cold is a placed call the agent transferred and left: the person who answered the placed
// call and the person of the transfer are both in it, and nothing else. The agent check is off,
// so only a leave can end the call.
func (s *MeteringSuite) cold() Placed {
	s.service.agentJoinTimeout = 0
	placed := s.place()
	s.answered(placed.CallType, placed.CallID, personSession)
	s.transfer(placed.CallID, "+15125550124")
	s.joined(placed.CallType, placed.CallID, transferredSession, "+15125550124")
	return placed
}

// notEnded checks, over a bounded time, that the call is not ended.
func (s *MeteringSuite) notEnded(callType, callID string) {
	s.Never(func() bool { return s.endedAtStream(callType, callID) }, 300*time.Millisecond, 10*time.Millisecond)
	s.Zero(s.logs.count("INFO", onlyPhones))
}

func (s *MeteringSuite) TestTheCallEndsWhenTheCallerHangsUpAfterAColdTransfer() {
	placed := s.cold()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession})

	s.left(placed.CallType, placed.CallID, personSession)

	s.True(s.endedAtStream(placed.CallType, placed.CallID))
	s.Equal(1, s.logs.count("INFO", onlyPhones))
}

func (s *MeteringSuite) TestTheCallEndsWhenThePersonOfATransferHangsUpFirst() {
	placed := s.cold()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: person, UserSessionID: personSession})

	s.left(placed.CallType, placed.CallID, transferredSession)

	s.True(s.endedAtStream(placed.CallType, placed.CallID))
}

// The caller of a call that arrived is a phone too: the person of a transfer who hangs up
// leaves them alone.
func (s *MeteringSuite) TestAnArrivedCallEndsWhenThePersonOfItsTransferHangsUp() {
	s.service.agentJoinTimeout = 0
	callID := "call-" + uuid.NewString()
	s.arrived(callID)
	s.joined(defaultCallType, callID, "caller-1", "+15125550125")
	s.transfer(callID, "+15125550124")
	s.joined(defaultCallType, callID, transferredSession, "+15125550124")
	s.deployment.PutCallParticipants(defaultCallType, callID, chattest.Participant{UserID: "sip-+15125550125", UserSessionID: "caller-1"})

	s.left(defaultCallType, callID, transferredSession)

	s.True(s.endedAtStream(defaultCallType, callID))
}

// Stream does not order its events: the phone that left can still be listed.
func (s *MeteringSuite) TestAPhoneStreamStillListsAfterItLeftDoesNotKeepTheCall() {
	placed := s.cold()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: person, UserSessionID: personSession},
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession})

	s.left(placed.CallType, placed.CallID, personSession)

	s.True(s.endedAtStream(placed.CallType, placed.CallID))
}

func (s *MeteringSuite) TestACallWithAnAppUserLeftInItIsNotEnded() {
	placed := s.cold()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession},
		chattest.Participant{UserID: "user-42", UserSessionID: "user-session"})

	s.left(placed.CallType, placed.CallID, personSession)

	s.notEnded(placed.CallType, placed.CallID)
	s.Equal(1, s.logs.count("DEBUG", someoneLeft))
}

// A warm transfer keeps the agent in the call until the person answers.
func (s *MeteringSuite) TestACallWithItsAgentLeftInItIsNotEnded() {
	placed := s.cold()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession},
		chattest.Participant{UserID: "agent-1", UserSessionID: "agent-session"})

	s.left(placed.CallType, placed.CallID, personSession)

	s.notEnded(placed.CallType, placed.CallID)
}

// A phone that only rings is not in the call: the caller who hangs up while the transfer rings
// leaves nobody, and the call is not ended under the ringing leg.
func (s *MeteringSuite) TestACallWhoseTransferStillRingsIsNotEnded() {
	s.service.agentJoinTimeout = 0
	placed := s.place()
	s.answered(placed.CallType, placed.CallID, personSession)
	s.transfer(placed.CallID, "+15125550124")
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID)

	s.left(placed.CallType, placed.CallID, personSession)

	s.notEnded(placed.CallType, placed.CallID)
}

// The router does not end a call it could not check.
func (s *MeteringSuite) TestACallStreamCouldNotListAfterALeaveIsNotEnded() {
	placed := s.cold()
	s.deployment.Fail(http.MethodGet, "/video/call/"+placed.CallType+"/"+placed.CallID)

	s.left(placed.CallType, placed.CallID, personSession)

	s.notEnded(placed.CallType, placed.CallID)
	s.Equal(1, s.logs.count("WARN", notListedAfter))
}

// A leave the router has no leg for is not a call of a phone it bills, and asks Stream nothing.
func (s *MeteringSuite) TestALeaveOfAnUnknownPhoneEndsNoCall() {
	s.service.agentJoinTimeout = 0
	callID := "call-" + uuid.NewString()
	s.deployment.PutCallParticipants(defaultCallType, callID, chattest.Participant{UserID: transferred, UserSessionID: transferredSession})

	s.left(defaultCallType, callID, "stranger-1")

	s.notEnded(defaultCallType, callID)
}
