//go:build integration

package phone

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation/chattest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Stream SIP presses on the participant whose user session the leg holds, not on another phone
// of the call.
func (s *OutcomeSuite) TestStreamSIPPressesOnThePhoneOfATwilioOrSIPTrunkLeg() {
	for _, vendor := range []string{"twilio", SIPTrunkVendor} {
		leg := s.pressLeg(vendor, 0, "phone-session-"+uuid.NewString())
		s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
			chattest.Participant{UserID: "agent-1", UserSessionID: "agent-session"},
			chattest.Participant{UserID: "sip-+15125550999", UserSessionID: "transferred-session"},
			chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})

		s.Require().NoError(s.service.SendDigits(s.ctx, s.customer, "", leg.VendorCallID, "1w2W#"), vendor)

		presses := s.deployment.Presses()
		s.Require().Len(presses, 1, vendor)
		s.Equal(leg.CallType+":"+leg.CallID, presses[0].CallCID, vendor)
		s.Equal("sip-+15125550123", presses[0].UserID, vendor)
		s.Equal(leg.ParticipantSession, presses[0].UserSessionID, vendor)
		s.Equal("1w2W#", presses[0].Digits, vendor)
		s.NotEmpty(presses[0].RequestID, vendor)
		s.SetupTest()
	}
	s.Empty(s.vendor.pressed, "no vendor is asked")
}

// Stream SIP presses a request id once, so a second press must not reuse the first one's id.
func (s *OutcomeSuite) TestEachPressHasItsOwnRequestID() {
	leg := s.pressLeg("twilio", 0, "phone-session-"+uuid.NewString())
	s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
		chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})

	s.Require().NoError(s.service.SendDigits(s.ctx, s.customer, "twilio", leg.VendorCallID, "1"))
	s.Require().NoError(s.service.SendDigits(s.ctx, s.customer, "twilio", leg.VendorCallID, "1"))

	presses := s.deployment.Presses()
	s.Require().Len(presses, 2)
	s.NotEqual(presses[0].RequestID, presses[1].RequestID)
}

// The agent's press tool reaches the same phone through its Line.
func (s *OutcomeSuite) TestALineOnATwilioLegPressesThroughStreamSIP() {
	leg := s.pressLeg("twilio", 0, "phone-session-"+uuid.NewString())
	s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
		chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})
	line := s.service.Line(s.ctx, LineOptions{
		Owner: routing.Owner{CustomerID: s.customer}, From: s.e164, VendorCallID: leg.VendorCallID,
	})

	s.True(line.Placed())
	s.Require().NoError(line.SendDigits(s.ctx, "42"))
	s.Require().Len(s.deployment.Presses(), 1)
	s.Equal("42", s.deployment.Presses()[0].Digits)
}

// The press goes to the Stream app the call is in, not the deployment's.
func (s *OutcomeSuite) TestAPressGoesToTheStreamAppOfTheCall() {
	own := chattest.NewServer(s.T())
	s.apps.mu.Lock()
	s.apps.own[s.customer], s.apps.pins[s.customer] = own, 7
	s.apps.mu.Unlock()
	leg := s.pressLeg("twilio", 7, "phone-session-"+uuid.NewString())
	own.PutCallParticipants(leg.CallType, leg.CallID,
		chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})

	s.Require().NoError(s.service.SendDigits(s.ctx, s.customer, "twilio", leg.VendorCallID, "9"))

	s.Len(own.Presses(), 1)
	s.Empty(s.deployment.Presses())
}

func (s *OutcomeSuite) TestAPressBeforeThePhoneJoinedIsRefusedAsNotJoined() {
	leg := s.pressLeg(SIPTrunkVendor, 0, "")

	err := s.service.SendDigits(s.ctx, s.customer, "", leg.VendorCallID, "1")

	s.ErrorIs(err, ErrNotJoined)
	s.Empty(s.deployment.Presses())
}

// A phone that left the call has no participant to press on, so nothing is sent for it.
func (s *OutcomeSuite) TestAPressOnAPhoneThatLeftTheCallFindsNoCall() {
	leg := s.pressLeg("twilio", 0, "phone-session-"+uuid.NewString())
	s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
		chattest.Participant{UserID: "agent-1", UserSessionID: "agent-session"})

	err := s.service.SendDigits(s.ctx, s.customer, "", leg.VendorCallID, "1")

	s.ErrorIs(err, ErrCallNotFound)
	s.Empty(s.deployment.Presses())
}

// A leg that ended is not pressed on, even while Stream still lists its phone for a moment.
func (s *OutcomeSuite) TestAPressOnALegThatEndedFindsNoCall() {
	leg := s.pressLeg("twilio", 0, "phone-session-"+uuid.NewString())
	s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
		chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})
	_, err := s.store.CallLegs.EndCall(s.ctx, everyApp, leg.CallType, leg.CallID, s.clock.now(), s.clock.now())
	s.Require().NoError(err)

	err = s.service.SendDigits(s.ctx, s.customer, "", leg.VendorCallID, "1")

	s.ErrorIs(err, ErrCallNotFound)
	s.Empty(s.deployment.Presses())
}

func (s *OutcomeSuite) TestAnotherCustomerCannotPressThroughStreamSIP() {
	leg := s.pressLeg("twilio", 0, "phone-session-"+uuid.NewString())
	s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
		chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})

	err := s.service.SendDigits(s.ctx, "customer-"+uuid.NewString(), "", leg.VendorCallID, "1")

	s.ErrorIs(err, ErrCallNotFound)
	s.Empty(s.deployment.Presses())
}

// Stream's status and code decide the error, never its text: a 400 with code 147 and a 429 can
// be sent again, a 403 means Stream SIP is off for this call, a 404 is a phone not in the call.
func (s *OutcomeSuite) TestStreamsRefusalOfAPressIsReadByItsStatusAndCode() {
	for name, refusal := range map[string]struct {
		refusal chattest.Refusal
		want    error
	}{
		"not reachable":   {chattest.Refusal{Status: http.StatusBadRequest, Code: 147, Message: "not reachable"}, ErrPressBusy},
		"queue full":      {chattest.Refusal{Status: http.StatusTooManyRequests, Code: 9, Message: "busy"}, ErrPressBusy},
		"not available":   {chattest.Refusal{Status: http.StatusForbidden, Code: 17, Message: "not available"}, ErrSIPPressOff},
		"not in the call": {chattest.Refusal{Status: http.StatusNotFound, Code: 16, Message: "no participant"}, ErrCallNotFound},
		"invalid digits":  {chattest.Refusal{Status: http.StatusBadRequest, Code: 4, Message: "digits must be"}, nil},
	} {
		leg := s.pressLeg("twilio", 0, "phone-session-"+uuid.NewString())
		s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
			chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})
		s.deployment.RefuseWith(http.MethodPost, "/sip_dtmf", refusal.refusal)

		err := s.service.SendDigits(s.ctx, s.customer, "twilio", leg.VendorCallID, "90718")

		s.Require().Error(err, name)
		if refusal.want != nil {
			s.ErrorIs(err, refusal.want, name)
		} else {
			for _, known := range []error{ErrPressBusy, ErrSIPPressOff, ErrCallNotFound, ErrInvalid} {
				s.NotErrorIs(err, known, name)
			}
		}
		s.NotContains(err.Error(), "90718", name)
		s.SetupTest()
	}
}

func (s *OutcomeSuite) TestAnyOtherRefusalOfAPressIsNotOneTheCallerCanAct() {
	leg := s.pressLeg("twilio", 0, "phone-session-"+uuid.NewString())
	s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
		chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})
	s.deployment.FailWith(http.MethodPost, "/sip_dtmf", http.StatusInternalServerError)

	err := s.service.SendDigits(s.ctx, s.customer, "twilio", leg.VendorCallID, "90718")

	s.Require().Error(err)
	for _, known := range []error{ErrPressBusy, ErrSIPPressOff, ErrCallNotFound, ErrInvalid} {
		s.NotErrorIs(err, known)
	}
	s.NotContains(err.Error(), "90718")
}

// An unknown answer of Stream keeps only its status and code, because its message can hold the
// digits and the error goes to the log.
func (s *OutcomeSuite) TestAnUnknownStreamAnswerKeepsNoTextOfStreams() {
	leg := s.pressLeg("twilio", 0, "phone-session-"+uuid.NewString())
	s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
		chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})
	s.deployment.RefuseWith(http.MethodPost, "/sip_dtmf",
		chattest.Refusal{Status: http.StatusInternalServerError, Code: 4, Message: "could not send *90718# to the phone"})

	err := s.service.SendDigits(s.ctx, s.customer, "twilio", leg.VendorCallID, "*90718#")

	s.Require().Error(err)
	s.NotContains(err.Error(), "90718")
	s.Contains(err.Error(), "stream answered 500 with code 4")
}

// A press whose caller left while Stream had not answered yet is a cancelled press, not a
// failure of Stream's.
func (s *OutcomeSuite) TestAPressCancelledWhileStreamAnswersIsCancelled() {
	leg := s.pressLeg("twilio", 0, "phone-session-"+uuid.NewString())
	s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
		chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})
	waiting, _ := s.deployment.Hold("/sip_dtmf")
	ctx, cancel := context.WithCancel(s.ctx)
	go func() {
		<-waiting
		cancel()
	}()

	err := s.service.SendDigits(ctx, s.customer, "twilio", leg.VendorCallID, "1")

	s.ErrorIs(err, context.Canceled)
	s.NotContains(err.Error(), "stream answered")
}

// Stream SIP takes at most 64 keys and pauses in one press, so a longer one is the caller's to
// split, refused before Stream is asked.
func (s *OutcomeSuite) TestAPressOfMoreKeysThanStreamSIPTakesIsRefusedBeforeStreamIsAsked() {
	leg := s.pressLeg(SIPTrunkVendor, 0, "phone-session-"+uuid.NewString())
	s.deployment.PutCallParticipants(leg.CallType, leg.CallID,
		chattest.Participant{UserID: "sip-+15125550123", UserSessionID: leg.ParticipantSession})

	err := s.service.SendDigits(s.ctx, s.customer, "", leg.VendorCallID, strings.Repeat("1", 65))
	s.ErrorIs(err, ErrInvalid)
	s.Empty(s.deployment.Presses())

	s.Require().NoError(s.service.SendDigits(s.ctx, s.customer, "", leg.VendorCallID, strings.Repeat("1", 64)))
	s.Len(s.deployment.Presses(), 1)
}

// pressLeg opens an outbound leg of vendor in the Stream app app; session is the phone's user
// session, and "" means the phone has not joined.
func (s *OutcomeSuite) pressLeg(vendor string, app int64, session string) store.CallLeg {
	leg := store.CallLeg{
		CustomerID: s.customer, StreamAppPK: app, CallType: "default", CallID: "call-" + uuid.NewString(),
		Vendor: vendor, VendorCallID: "v-" + uuid.NewString(), Direction: store.Outbound,
		LocalNumber: s.e164, RemoteNumber: "+15125550123", DialedAt: s.clock.now(), ParticipantSession: session,
	}
	if session != "" {
		started := s.clock.now().Add(time.Second)
		leg.StartedAt = &started
	}
	_, err := s.store.CallLegs.Open(s.ctx, &leg)
	s.Require().NoError(err)
	return leg
}
