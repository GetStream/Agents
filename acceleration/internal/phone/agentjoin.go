package phone

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/dlc"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// agentCheckTimeout bounds each Stream request of the agent check: the read of who is in the
// call, and the end of the call.
const agentCheckTimeout = 10 * time.Second

// awaitAgent checks, agentJoinTimeout after the phone of an outbound leg joined, that someone
// besides that phone is in the call. Nothing else makes sure that an agent is in a call the
// router placed. Without this check, the person who answers hears silence until they hang up.
func (s *Service) awaitAgent(ctx context.Context, leg store.CallLeg) {
	if leg.Direction == store.Outbound {
		s.checkAgentLater(ctx, leg)
	}
}

// OtherLeft starts the agent check when anybody but a phone leaves a call after a transfer, because
// nothing else ends a call whose agent leaves last. The wait gives an agent time to reconnect.
func (s *Service) OtherLeft(ctx context.Context, scope store.AppScope, callType, callID string) error {
	if s.store == nil {
		return nil
	}
	leg, found, err := s.store.CallLegs.LeftBehind(ctx, scope, callType, callID, s.now().Add(-dlc.RingWindow))
	if err != nil || !found {
		return err
	}
	s.checkAgentLater(ctx, leg)
	return nil
}

// checkAgentLater runs checkAgent after agentJoinTimeout, off the hook request. A process that
// stops first does not do the check, and the call continues.
func (s *Service) checkAgentLater(ctx context.Context, leg store.CallLeg) {
	if s.agentJoinTimeout <= 0 {
		return
	}
	go func() {
		select {
		case <-s.agentWait(s.agentJoinTimeout):
		case <-s.closing:
			return
		}
		// Go picks either ready case of a select at random, so a wait that ended as Close ran
		// can win over closing.
		select {
		case <-s.closing:
			return
		default:
		}
		s.checkAgent(context.WithoutCancel(ctx), leg)
	}()
}

// checkAgent asks Stream once who is in the call of a leg whose phone joined. Stream lists a
// router agent, a self-hosted agent, an app user and another phone the same way, so any user
// session besides the leg's phone keeps the call. A call with only the phone in it is ended. A
// call whose phone is gone is left alone, because the person hung up. A call that Stream could
// not list is left alone too: the router does not end a call that it could not check. An agent
// that joins between the read and the end is ended with the call. One read cannot prevent
// this, and the time between the two is one Stream request.
func (s *Service) checkAgent(ctx context.Context, leg store.CallLeg) {
	attributes := []any{"call", leg.CallType + ":" + leg.CallID, "app_id", leg.CustomerID, "from", leg.LocalNumber,
		"to", leg.RemoteNumber, "vendor", leg.Vendor, "vendor_call_id", leg.VendorCallID, "waited", s.agentJoinTimeout}
	reading, cancel := context.WithTimeout(ctx, agentCheckTimeout)
	defer cancel()
	participants, err := s.callParticipants(reading, leg.CustomerID, leg.StreamAppPK, leg.CallType, leg.CallID)
	if err != nil {
		s.logger.WarnContext(ctx, "could not ask Stream who is in the call; the call continues", append(attributes, "error", err)...)
		return
	}
	phoneIn, others := false, false
	for _, participant := range participants {
		if participant == leg.ParticipantSession {
			phoneIn = true
		} else {
			others = true
		}
	}
	switch {
	case !phoneIn:
		s.logger.DebugContext(ctx, "the phone left the call before the agent check", attributes...)
	case others:
		s.logger.DebugContext(ctx, "someone besides the phone is in the call", attributes...)
	default:
		s.logger.InfoContext(ctx, "no agent joined the call; ending it", attributes...)
		ctx, cancel := context.WithTimeout(ctx, agentCheckTimeout)
		defer cancel()
		if err := s.EndCall(ctx, leg.CustomerID, leg.StreamAppPK, leg.CallType, leg.CallID); err != nil {
			s.logger.WarnContext(ctx, "could not end a call no agent joined; it continues until the person hangs up",
				append(attributes, "error", err)...)
		}
	}
}

// endIfOnlyPhones ends the call when a phone leaves and one phone is left, because after a
// transfer nothing else hangs up the other side (a SIP address can stay on for four hours).
// If somebody else is still listed beside that phone, it starts the agent check instead, because
// an agent that leaves together with the caller can still be listed, and nothing checks again.
// Only a session with a leg of this call is a phone, since apps can give any user a phone's id.
// It ignores a cancelled hook request, because Stream delivers the leave again, finds the leg
// ended, and never calls this function a second time.
func (s *Service) endIfOnlyPhones(ctx context.Context, scope store.AppScope, leg store.CallLeg) {
	ctx = context.WithoutCancel(ctx)
	attributes := []any{"call", leg.CallType + ":" + leg.CallID, "app_id", leg.CustomerID, "vendor", leg.Vendor, "left", leg.ParticipantSession}
	reading, cancel := context.WithTimeout(ctx, agentCheckTimeout)
	defer cancel()
	participants, err := s.callParticipants(reading, leg.CustomerID, leg.StreamAppPK, leg.CallType, leg.CallID)
	if err != nil {
		s.logger.WarnContext(ctx, "could not ask Stream who is left in the call; the call continues", append(attributes, "error", err)...)
		return
	}
	legs, err := s.store.CallLegs.OfParticipants(ctx, scope, leg.CallType, leg.CallID, participants)
	if err != nil {
		s.logger.WarnContext(ctx, "could not tell who is left in the call; the call continues", append(attributes, "error", err)...)
		return
	}
	phones := make(map[string]store.CallLeg, len(legs))
	for _, known := range legs {
		phones[known.ParticipantSession] = known
	}
	var open []store.CallLeg
	others := false
	for _, participant := range participants {
		known, phone := phones[participant]
		if !phone {
			others = true
		} else if known.EndedAt == nil {
			// Stream can still list a phone that left, so only a phone with an open leg counts.
			open = append(open, known)
		}
	}
	if others {
		s.logger.DebugContext(ctx, "someone besides phones is left in the call", attributes...)
	}
	if len(open) != 1 {
		return
	}
	if others {
		s.checkAgentLater(ctx, open[0])
		return
	}
	s.logger.InfoContext(ctx, "one phone is left in the call; ending it", attributes...)
	ending, cancel := context.WithTimeout(ctx, agentCheckTimeout)
	defer cancel()
	if err := s.EndCall(ending, leg.CustomerID, leg.StreamAppPK, leg.CallType, leg.CallID); err != nil {
		s.logger.WarnContext(ctx, "could not end a call with one phone left; it continues until that phone hangs up",
			append(attributes, "error", err)...)
	}
}

// callParticipants are the user sessions in a call now, in the app the customer's line is in.
func (s *Service) callParticipants(ctx context.Context, customer string, app int64, callType, callID string) ([]string, error) {
	stream, err := s.streamForApp(ctx, customer, app)
	if err != nil {
		return nil, err
	}
	return stream.CallParticipants(ctx, callType, callID)
}
