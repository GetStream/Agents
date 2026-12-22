//go:build integration

package phone

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation/chattest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

const (
	onlyPhones     = "one phone is left in the call; ending it"
	someoneLeft    = "someone besides phones is left in the call"
	notListedAfter = "could not ask Stream who is left in the call; the call continues"
)

// The person of a transfer, as Stream names their phone, and the user session it joins with.
const (
	transferredNumber  = "+15125550124"
	transferred        = "sip-" + transferredNumber
	transferredSession = "human-1"
	// The person of a second transfer.
	secondNumber  = "+15125550126"
	secondSession = "human-2"
	// The caller of a call that arrived.
	callerNumber  = "+15125550125"
	callerSession = "caller-1"
)

// The agent, the caller and the person of a second transfer, as Stream lists them in a call.
var (
	callerIn = chattest.Participant{UserID: "sip-" + callerNumber, UserSessionID: callerSession}
	agentIn  = chattest.Participant{UserID: "agent-1", UserSessionID: "agent-session"}
	secondIn = chattest.Participant{UserID: "sip-" + secondNumber, UserSessionID: secondSession}
)

// cold returns a placed call after a cold transfer: the agent has left, and the person who
// answered and the person of the transfer are in it. The agent check is off, so only a leave
// can end the call.
func (s *MeteringSuite) cold() Placed {
	s.service.agentJoinTimeout = 0
	placed := s.place()
	s.answered(placed.CallType, placed.CallID, personSession)
	s.transfer(placed.CallID, transferredNumber)
	s.joined(placed.CallType, placed.CallID, transferredSession, transferredNumber)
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

// The caller of an arrived call is a phone too. When the person of the transfer hangs up,
// only the caller is left, so the call ends.
func (s *MeteringSuite) TestAnArrivedCallEndsWhenThePersonOfItsTransferHangsUp() {
	s.service.agentJoinTimeout = 0
	callID := "call-" + uuid.NewString()
	s.arrived(callID)
	s.joined(defaultCallType, callID, callerSession, callerNumber)
	s.transfer(callID, transferredNumber)
	s.joined(defaultCallType, callID, transferredSession, transferredNumber)
	s.deployment.PutCallParticipants(defaultCallType, callID, callerIn)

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
		agentIn)

	s.left(placed.CallType, placed.CallID, personSession)

	s.notEnded(placed.CallType, placed.CallID)
}

// A phone that still rings is not in the call yet. When the caller hangs up during the ring,
// nobody is left, so the router does not end the call.
func (s *MeteringSuite) TestACallWhoseTransferStillRingsIsNotEnded() {
	s.service.agentJoinTimeout = 0
	placed := s.place()
	s.answered(placed.CallType, placed.CallID, personSession)
	s.transfer(placed.CallID, transferredNumber)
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

// A leave from a phone that has no leg in the router ends no call and asks Stream nothing.
func (s *MeteringSuite) TestALeaveOfAnUnknownPhoneEndsNoCall() {
	s.service.agentJoinTimeout = 0
	callID := "call-" + uuid.NewString()
	s.deployment.PutCallParticipants(defaultCallType, callID, chattest.Participant{UserID: transferred, UserSessionID: transferredSession})

	s.left(defaultCallType, callID, "stranger-1")

	s.notEnded(defaultCallType, callID)
}

// Apps can give any user a phone's id: a user the router has no leg for keeps the call, even
// when that user is the only one left.
func (s *MeteringSuite) TestAUserWithAPhonesIDButNoLegKeepsTheCall() {
	placed := s.cold()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: "sip-+15125550199", UserSessionID: "lookalike-1"})

	s.left(placed.CallType, placed.CallID, personSession)

	s.notEnded(placed.CallType, placed.CallID)
}

// Two people of two transfers are still talking when the caller hangs up.
func (s *MeteringSuite) TestACallWithTwoPhonesLeftIsNotEnded() {
	placed := s.cold()
	s.transfer(placed.CallID, secondNumber)
	s.joined(placed.CallType, placed.CallID, secondSession, secondNumber)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession},
		secondIn)

	s.left(placed.CallType, placed.CallID, personSession)

	s.notEnded(placed.CallType, placed.CallID)
}

// Stream stops waiting for the hook and cancels the hook request while the router asks who is
// left. Stream then delivers the leave again and finds the leg ended, so the first try must end the call.
func (s *MeteringSuite) TestACancelledHookRequestStillEndsTheCall() {
	placed := s.cold()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession})
	waiting, release := s.deployment.Hold("/video/call/" + placed.CallType + "/" + placed.CallID)
	ctx, cancel := context.WithCancel(s.ctx)
	done := make(chan error, 1)
	go func() {
		done <- s.service.Left(ctx, everyApp, placed.CallType, placed.CallID, personSession, time.Time{})
	}()

	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		s.FailNow("the router did not ask Stream who is left")
	}
	cancel()
	release()

	s.Require().NoError(<-done)
	s.True(s.endedAtStream(placed.CallType, placed.CallID))
}

// Stream can still list the caller who left while the transfer rings. That caller does not
// count as a phone that is left, so the call is not ended.
func (s *MeteringSuite) TestTheCallerWhoLeftIsNotCountedAsAPhoneThatIsLeft() {
	s.service.agentJoinTimeout = 0
	placed := s.place()
	s.answered(placed.CallType, placed.CallID, personSession)
	s.transfer(placed.CallID, transferredNumber)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID, chattest.Participant{UserID: person, UserSessionID: personSession})

	s.left(placed.CallType, placed.CallID, personSession)

	s.notEnded(placed.CallType, placed.CallID)
}

// Stream does not order its events: the leave of the person of a transfer can come before their
// join. The leg ends when the join arrives, and the caller who is left alone must not stay on.
func (s *MeteringSuite) TestACallEndsWhenThePersonOfATransfersLeaveComesBeforeTheirJoin() {
	s.service.agentJoinTimeout = 0
	placed := s.place()
	s.answered(placed.CallType, placed.CallID, personSession)
	s.transfer(placed.CallID, transferredNumber)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: person, UserSessionID: personSession})

	s.left(placed.CallType, placed.CallID, transferredSession)
	s.joined(placed.CallType, placed.CallID, transferredSession, transferredNumber)

	s.True(s.endedAtStream(placed.CallType, placed.CallID))
}

// otherLeft is anybody but a phone leaving a call, as the participant event says.
func (s *MeteringSuite) otherLeft(callType, callID string) {
	s.Require().NoError(s.service.OtherLeft(s.ctx, everyApp, callType, callID))
}

// agentLeavesLast is a call after a transfer whose caller hung up first and whose agent left
// next. Only the person of the transfer is in it, and the check of the agent's leave is waiting.
func (s *MeteringSuite) agentLeavesLast() (Placed, chan<- time.Time) {
	placed := s.cold()
	waits := s.agentWaits()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession},
		agentIn)
	s.left(placed.CallType, placed.CallID, personSession)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession})
	s.otherLeft(placed.CallType, placed.CallID)
	return placed, waits
}

func (s *MeteringSuite) TestTheCallEndsWhenItsAgentLeavesLastAfterATransfer() {
	placed, waits := s.agentLeavesLast()

	s.notEnded(placed.CallType, placed.CallID)
	s.waitEnds(waits)

	s.Eventually(func() bool { return s.endedAtStream(placed.CallType, placed.CallID) }, 5*time.Second, 10*time.Millisecond)
}

// keptByAJoin checks that a call whose agent left last goes on when other joins within the wait.
func (s *MeteringSuite) keptByAJoin(other chattest.Participant) {
	placed, waits := s.agentLeavesLast()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession}, other)
	s.waitEnds(waits)

	s.checked("DEBUG", someoneElse)
	s.False(s.endedAtStream(placed.CallType, placed.CallID))
}

// An agent that reconnects joins with a new user session, after Stream said the old one left.
func (s *MeteringSuite) TestAnAgentThatReconnectsWithinTheWaitKeepsTheCall() {
	s.keptByAJoin(chattest.Participant{UserID: "agent-1", UserSessionID: "agent-session-2"})
}

func (s *MeteringSuite) TestAnAppUserWhoJoinsWithinTheWaitKeepsTheCall() {
	s.keptByAJoin(chattest.Participant{UserID: "user-42", UserSessionID: "user-session"})
}

// The person of the transfer hung up first, so the leg that is left is the caller's.
func (s *MeteringSuite) TestAnArrivedCallEndsWhenItsAgentLeavesLastAfterATransfer() {
	s.service.agentJoinTimeout = 0
	callID := "call-" + uuid.NewString()
	s.arrived(callID)
	s.joined(defaultCallType, callID, callerSession, callerNumber)
	s.transfer(callID, transferredNumber)
	s.joined(defaultCallType, callID, transferredSession, transferredNumber)
	s.left(defaultCallType, callID, transferredSession)
	s.deployment.PutCallParticipants(defaultCallType, callID, callerIn)
	s.noWait()

	s.otherLeft(defaultCallType, callID)

	s.Eventually(func() bool { return s.endedAtStream(defaultCallType, callID) }, 5*time.Second, 10*time.Millisecond)
}

func (s *MeteringSuite) TestACallWithNoTransferIsNotEndedWhenItsAgentLeaves() {
	s.service.agentJoinTimeout = 0
	placed := s.place()
	s.answered(placed.CallType, placed.CallID, personSession)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID, chattest.Participant{UserID: person, UserSessionID: personSession})
	s.noWait()

	s.otherLeft(placed.CallType, placed.CallID)

	s.neverEnded(placed.CallType, placed.CallID)
}

func (s *MeteringSuite) TestALeaveFromAVideoCallAsksStreamNothing() {
	s.noWait()
	callID := "call-" + uuid.NewString()

	s.otherLeft(defaultCallType, callID)

	s.asksNoMore(callID, 0)
}

// asked is how many requests about a call Stream got.
func (s *MeteringSuite) asked(callID string) int {
	asked := 0
	for _, request := range s.deployment.Requests(s.deployment.Key) {
		if strings.Contains(request.Path, callID) {
			asked++
		}
	}
	return asked
}

// asksNoMore checks, over a bounded time, that Stream got exactly want requests about a call.
func (s *MeteringSuite) asksNoMore(callID string, want int) {
	s.Never(func() bool { return s.asked(callID) != want }, 300*time.Millisecond, 10*time.Millisecond)
}

func (s *MeteringSuite) TestALeaveInARouterWithNoDatabaseStartsNoCheck() {
	s.noWait()
	s.service.store = nil

	s.otherLeft(defaultCallType, "call-"+uuid.NewString())
}

// The caller left first, but Stream still lists them when the second phone leaves.
func (s *MeteringSuite) TestAPhoneThatLeftEarlierDoesNotKeepTheCall() {
	placed := s.cold()
	s.transfer(placed.CallID, secondNumber)
	s.joined(placed.CallType, placed.CallID, secondSession, secondNumber)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession}, secondIn)
	s.left(placed.CallType, placed.CallID, personSession)
	s.notEnded(placed.CallType, placed.CallID)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: person, UserSessionID: personSession}, secondIn)

	s.left(placed.CallType, placed.CallID, transferredSession)

	s.True(s.endedAtStream(placed.CallType, placed.CallID))
}

// Both phones hang up at once, and Stream still lists both at each leave.
func (s *MeteringSuite) TestTwoPhonesThatLeaveTogetherEndTheCallOnce() {
	placed := s.cold()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: person, UserSessionID: personSession},
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession})

	s.left(placed.CallType, placed.CallID, personSession)
	s.left(placed.CallType, placed.CallID, transferredSession)

	s.True(s.endedAtStream(placed.CallType, placed.CallID))
	s.Equal(1, s.logs.count("INFO", onlyPhones))
}

// The router does not end a call when it cannot tell who is a phone.
func (s *MeteringSuite) TestACallWhoseLegsCouldNotBeReadIsNotEnded() {
	placed := s.cold()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession})
	s.failing.fail("participant_session IN ('"+transferredSession+"')", 1)

	s.left(placed.CallType, placed.CallID, personSession)

	s.notEnded(placed.CallType, placed.CallID)
	s.Equal(1, s.logs.count("WARN", "could not tell who is left in the call; the call continues"))
}

// The leave of the transfer's person arrives while the router connects their join.
func (s *MeteringSuite) TestTheCallEndsWhenTheLeaveOfATransferRacesItsJoin() {
	s.service.agentJoinTimeout = 0
	placed := s.place()
	s.answered(placed.CallType, placed.CallID, personSession)
	s.transfer(placed.CallID, transferredNumber)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID, chattest.Participant{UserID: person, UserSessionID: personSession})
	s.service.connecting = func() {
		s.service.connecting = nil
		s.left(placed.CallType, placed.CallID, transferredSession)
	}

	s.joined(placed.CallType, placed.CallID, transferredSession, transferredNumber)

	s.True(s.endedAtStream(placed.CallType, placed.CallID))
}

// Stream cancels the join's request while the router asks who is left. The leave was used, so it
// must be forgotten, and the join must not fail.
func (s *MeteringSuite) TestACancelledJoinForgetsTheLeaveItUsed() {
	s.service.agentJoinTimeout = 0
	placed := s.place()
	s.answered(placed.CallType, placed.CallID, personSession)
	s.transfer(placed.CallID, transferredNumber)
	s.left(placed.CallType, placed.CallID, transferredSession)
	waiting, release := s.deployment.Hold("/video/call/" + placed.CallType + "/" + placed.CallID)
	ctx, cancel := context.WithCancel(s.ctx)
	done := make(chan error, 1)
	go func() {
		done <- s.service.Connect(ctx, everyApp, placed.CallType, placed.CallID, "session-1", transferredSession, transferredNumber, time.Time{})
	}()

	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		s.FailNow("the router did not ask Stream who is left")
	}
	cancel()
	release()

	s.Require().NoError(<-done)
	s.Zero(s.kept(placed.CallID))
}

// ownAppCall is a placed call in an app of the customer's own, ringing the person of a transfer.
type ownAppCall struct {
	Placed
	app   *chattest.Server
	scope store.AppScope
}

func (s *MeteringSuite) inAnAppOfItsOwn() ownAppCall {
	call := ownAppCall{app: chattest.NewServer(s.T()), scope: store.AppScope{App: 4242}}
	s.service.apps.(*testApps).give(s.customer, 4242, call.app)
	s.service.agentJoinTimeout = 0
	call.Placed = s.place()
	s.joins(call, personSession, "")
	s.transfers(call, transferredNumber)
	return call
}

func (s *MeteringSuite) transfers(call ownAppCall, human string) {
	_, err := s.service.Transfer(s.ctx, TransferRequest{Owner: s.owner(), From: s.e164, To: human, CallID: call.CallID, StreamApp: 4242})
	s.Require().NoError(err)
}

func (s *MeteringSuite) joins(call ownAppCall, participant, number string) {
	s.Require().NoError(s.service.Connect(s.ctx, call.scope, call.CallType, call.CallID, "session-1", participant, number, time.Time{}))
}

func (s *MeteringSuite) leaves(call ownAppCall, participant string) {
	s.Require().NoError(s.service.Left(s.ctx, call.scope, call.CallType, call.CallID, participant, time.Time{}))
}

// endedIn reports whether app was asked to end a call.
func (s *MeteringSuite) endedIn(app *chattest.Server) bool {
	for _, request := range app.Requests(app.Key) {
		if request.Method == http.MethodPost && strings.HasSuffix(request.Path, "/mark_ended") {
			return true
		}
	}
	return false
}

func (s *MeteringSuite) TestACallInAnAppOfItsOwnIsEndedThere() {
	call := s.inAnAppOfItsOwn()
	s.joins(call, transferredSession, transferredNumber)
	call.app.PutCallParticipants(call.CallType, call.CallID, chattest.Participant{UserID: transferred, UserSessionID: transferredSession})

	s.leaves(call, personSession)

	s.True(s.endedIn(call.app))
	s.False(s.endedIn(s.deployment))
}

// withALookalike is inAnAppOfItsOwn with one user left in the call, whose session is that of a
// phone in a call of the deployment's app with the same id.
func (s *MeteringSuite) withALookalike() ownAppCall {
	call := s.inAnAppOfItsOwn()
	now := s.clock.now()
	opened, err := s.store.CallLegs.Open(s.ctx, &store.CallLeg{
		CustomerID: s.customer, CallType: call.CallType, CallID: call.CallID, StreamSessionID: "other-app-session",
		ParticipantSession: "lookalike-1", Vendor: s.vendor.vendor, Direction: store.Inbound, DialedAt: now, StartedAt: &now,
	})
	s.Require().NoError(err)
	s.Require().True(opened)
	call.app.PutCallParticipants(call.CallType, call.CallID, chattest.Participant{UserID: "sip-+15125550199", UserSessionID: "lookalike-1"})
	return call
}

func (s *MeteringSuite) TestAPhoneOfAnotherAppsCallIsNoPhoneWhenAPhoneLeaves() {
	call := s.withALookalike()

	s.leaves(call, personSession)

	s.False(s.endedIn(call.app))
}

func (s *MeteringSuite) TestAPhoneOfAnotherAppsCallIsNoPhoneWhenALeaveCameBeforeItsJoin() {
	call := s.withALookalike()
	s.leaves(call, transferredSession)

	s.joins(call, transferredSession, transferredNumber)

	s.False(s.endedIn(call.app))
}

func (s *MeteringSuite) TestAPhoneOfAnotherAppsCallIsNoPhoneWhenALeaveRacesItsJoin() {
	call := s.withALookalike()
	s.service.connecting = func() {
		s.service.connecting = nil
		s.leaves(call, transferredSession)
	}

	s.joins(call, transferredSession, transferredNumber)

	s.False(s.endedIn(call.app))
}

// The person of a second transfer joined and left before the transfer's leg was written.
func (s *MeteringSuite) TestTheCallEndsWhenATransfersLegOpensAlreadyEnded() {
	call := s.inAnAppOfItsOwn()
	s.joins(call, transferredSession, transferredNumber)
	s.leaves(call, transferredSession)
	s.joins(call, secondSession, secondNumber)
	s.leaves(call, secondSession)
	call.app.PutCallParticipants(call.CallType, call.CallID, chattest.Participant{UserID: person, UserSessionID: personSession})

	s.transfers(call, secondNumber)

	s.True(s.endedIn(call.app))
}

// leaveTogether is a call after a transfer whose caller and agent leave at the same moment. The
// agent's leave is handled first, and Stream still lists the agent when the caller's is handled.
func (s *MeteringSuite) leaveTogether() (Placed, chan<- time.Time) {
	placed := s.cold()
	waits := s.agentWaits()
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession},
		agentIn)
	s.otherLeft(placed.CallType, placed.CallID)
	s.left(placed.CallType, placed.CallID, personSession)
	return placed, waits
}

func (s *MeteringSuite) TestTheCallEndsWhenTheCallerAndTheAgentLeaveTogether() {
	placed, waits := s.leaveTogether()
	s.notEnded(placed.CallType, placed.CallID)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession})

	s.waitEnds(waits)

	s.Eventually(func() bool { return s.endedAtStream(placed.CallType, placed.CallID) }, 5*time.Second, 10*time.Millisecond)
}

// The person of the transfer and the agent leave together, so the leg that is left is the caller's.
func (s *MeteringSuite) TestAnArrivedCallEndsWhenThePersonOfItsTransferAndTheAgentLeaveTogether() {
	s.service.agentJoinTimeout = 0
	callID := "call-" + uuid.NewString()
	s.arrived(callID)
	s.joined(defaultCallType, callID, callerSession, callerNumber)
	s.transfer(callID, transferredNumber)
	s.joined(defaultCallType, callID, transferredSession, transferredNumber)
	waits := s.agentWaits()
	s.deployment.PutCallParticipants(defaultCallType, callID, callerIn, agentIn)
	s.left(defaultCallType, callID, transferredSession)
	s.deployment.PutCallParticipants(defaultCallType, callID, callerIn)

	s.waitEnds(waits)

	s.Eventually(func() bool { return s.endedAtStream(defaultCallType, callID) }, 5*time.Second, 10*time.Millisecond)
}

func (s *MeteringSuite) TestAnAgentThatStaysAfterTheCallerLeftKeepsTheCall() {
	placed, waits := s.leaveTogether()

	s.waitEnds(waits)

	s.checked("DEBUG", someoneElse)
	s.notEnded(placed.CallType, placed.CallID)
}

func (s *MeteringSuite) TestTwoPhonesAndAnAgentLeftStartNoCheck() {
	placed := s.cold()
	s.transfer(placed.CallID, secondNumber)
	s.joined(placed.CallType, placed.CallID, secondSession, secondNumber)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession},
		secondIn,
		agentIn)
	s.noWait()
	before := s.asked(placed.CallID)

	s.left(placed.CallType, placed.CallID, personSession)

	s.asksNoMore(placed.CallID, before+1)
	s.notEnded(placed.CallType, placed.CallID)
}

// The caller of a call with no transfer hangs up, and the agent is still in it.
func (s *MeteringSuite) TestACallerWhoLeavesOnlyTheAgentStartsNoCheck() {
	s.noWait()
	callID := "call-" + uuid.NewString()
	s.arrived(callID)
	s.joined(defaultCallType, callID, callerSession, callerNumber)
	s.deployment.PutCallParticipants(defaultCallType, callID, agentIn)
	before := s.asked(callID)

	s.left(defaultCallType, callID, callerSession)

	s.asksNoMore(callID, before+1)
	s.notEnded(defaultCallType, callID)
}

// secondTry is a call whose first transfer nobody answered. The router dialled a second person after
// gap. That person is in the call, the caller has left, and the agent leaves last.
func (s *MeteringSuite) secondTry(gap time.Duration) Placed {
	s.service.agentJoinTimeout = 0
	placed := s.place()
	s.answered(placed.CallType, placed.CallID, personSession)
	s.transfer(placed.CallID, secondNumber)
	s.clock.advance(gap)
	s.transfer(placed.CallID, transferredNumber)
	s.joined(placed.CallType, placed.CallID, transferredSession, transferredNumber)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession},
		agentIn)
	s.left(placed.CallType, placed.CallID, personSession)
	s.deployment.PutCallParticipants(placed.CallType, placed.CallID,
		chattest.Participant{UserID: transferred, UserSessionID: transferredSession})
	s.noWait()
	return placed
}

func (s *MeteringSuite) TestAnUnansweredTransferDoesNotKeepTheCallOnceItCannotRing() {
	placed := s.secondTry(2 * time.Minute)

	s.otherLeft(placed.CallType, placed.CallID)

	s.Eventually(func() bool { return s.endedAtStream(placed.CallType, placed.CallID) }, 5*time.Second, 10*time.Millisecond)
}

func (s *MeteringSuite) TestATransferThatCanStillRingKeepsTheCall() {
	placed := s.secondTry(2*time.Minute - time.Second)
	before := s.asked(placed.CallID)

	s.otherLeft(placed.CallType, placed.CallID)

	s.asksNoMore(placed.CallID, before)
	s.notEnded(placed.CallType, placed.CallID)
}
