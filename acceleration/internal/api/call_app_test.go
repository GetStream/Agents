//go:build integration

package api

import (
	"context"
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// CallAppSuite covers the Stream app a call is in, read from the running sessions and the call's lines.
type CallAppSuite struct {
	RouterSuite
	own int64
}

func TestCallAppSuite(t *testing.T) {
	runSuite(t, new(CallAppSuite))
}

// The suite's customer acts in a Stream app of its own, so its sessions may name a call.
func (s *CallAppSuite) SetupTest() {
	s.own = streamAppID()
	s.useApp(s.numberedApp(s.own))
	s.giveApp(s.customerID(), s.own, "key-"+s.customerID())
}

// call is a call nobody has named before.
func (s *CallAppSuite) call(callType string) SessionCall {
	return SessionCall{Type: callType, Id: "call-" + s.utils.uuid()}
}

// pin gives a call lines made in the app given, as a placed call's are.
func (s *CallAppSuite) pin(call SessionCall, app int64) {
	s.Require().NoError(s.store.CallResources.Insert(s.T().Context(), &store.CallResource{
		TrunkID: "trunk-" + s.utils.uuid(), RouteID: "route-" + s.utils.uuid(),
		CallType: call.Type, CallID: call.Id, CustomerID: s.customerID(), StreamAppPK: app,
	}))
}

// The session is on the call in its own app. A human transferred by the app of newer lines would
// wait in an empty call.
func (s *CallAppSuite) TestTheAppOfACallASessionIsRunningIsTheSessions() {
	call := s.call("default")
	s.serverClient.createSession(CreateSessionRequest{StartVoice: pointerTo(true), Call: &call})
	s.pin(call, 4242)

	live, err := s.router.callApp(s.T().Context(), s.customerID(), call.Type, call.Id)
	s.NoError(err)
	s.Equal(s.own, live)
	pinned, err := s.router.callPinApp(s.T().Context(), s.customerID(), call.Type, call.Id)
	s.NoError(err)
	s.Equal(int64(4242), pinned)
	s.Equal(apierr.ErrCallInAnotherApp, s.router.refuseCallOutside(s.T().Context(), s.customerID(), call, 4242))
	s.NoError(s.router.refuseCallOutside(s.T().Context(), s.customerID(), call, s.own))
}

// A call left without a type is an agent call, so a session running one is found by its id alone.
func (s *CallAppSuite) TestACallWithNoTypeIsAnAgentCall() {
	call := s.call("agent")
	s.serverClient.createSession(CreateSessionRequest{StartVoice: pointerTo(true), Call: &call})
	s.pin(call, 4242)

	app, err := s.router.callApp(s.T().Context(), s.customerID(), "", call.Id)

	s.NoError(err)
	s.Equal(s.own, app)
}

// Two calls of one id are different calls when their types differ, and so are two of one type.
func (s *CallAppSuite) TestASessionOnAnotherCallSaysNothingOfThisOne() {
	running := s.call("default")
	s.serverClient.createSession(CreateSessionRequest{StartVoice: pointerTo(true), Call: &running})
	for _, other := range []SessionCall{{Type: "agent", Id: running.Id}, s.call("default")} {
		s.pin(other, 4242)

		app, err := s.router.callApp(s.T().Context(), s.customerID(), other.Type, other.Id)

		s.NoError(err)
		s.Equal(int64(4242), app)
	}
}

// Another customer's session on a call of the same name is on a call of its own.
func (s *CallAppSuite) TestAnotherCustomersSessionSaysNothingOfThisCustomersCall() {
	call := s.call("default")
	s.serverClient.createSession(CreateSessionRequest{StartVoice: pointerTo(true), Call: &call})
	other := streamAppID()
	s.useApp(s.numberedApp(other))
	s.giveApp(s.customerID(), other, "key-"+s.customerID())

	app, err := s.router.callApp(s.T().Context(), s.customerID(), call.Type, call.Id)

	s.NoError(err)
	s.Equal(other, app)
}

// A failed read answered as no lines would place the call in the customer's own app.
func (s *CallAppSuite) TestAnAppThatCannotBeReadIsAnErrorAndNotNoApp() {
	call := s.call("default")
	cancelled, cancel := context.WithCancel(s.T().Context())
	cancel()

	_, err := s.router.callPinApp(cancelled, s.customerID(), call.Type, call.Id)
	s.ErrorIs(err, context.Canceled)
	_, err = s.router.callApp(cancelled, s.customerID(), call.Type, call.Id)
	s.ErrorIs(err, context.Canceled)
	s.ErrorIs(s.router.refuseCallOutside(cancelled, s.customerID(), call, s.own), context.Canceled)
}
