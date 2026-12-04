package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/redis/rueidis"

	"github.com/GetStream/Vision-Agents/acceleration/internal/activity"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// callPlans are the answers a vendor's call webhook gives, each in that vendor's dialect.
type callPlans struct {
	// vendor names the vendor in the store and in every line logged about its calls.
	vendor string
	// brand is the vendor's name spelled as its own docs spell it, for log lines.
	brand string
	// answeredFor is how long an answered call is remembered, so how long a copy of a signed call is refused.
	answeredFor time.Duration
	// sidLimit is the longest CallSid that is marked; a call with a longer one, or none, is hung up.
	sidLimit     int
	renderDial   func(phone.Bridge) (phone.Plan, error)
	renderReject func() phone.Plan
	renderHangup func() phone.Plan
}

// callMarkTimeout bounds marking or forgetting a CallSid, as twilioAlertMarkTimeout does an
// alert's: one SET of one key is answered in well under a millisecond by a Redis that is up.
const callMarkTimeout = time.Second

// answerCallOnce answers a vendor's signed call as answerCall does, but only the first time its
// CallSid is seen. A signed call may be sent again by anyone who holds a copy, and each answer
// holds the trunk's credentials. A vendor may send a call again, for example when its voice URL
// returns an error. So the CallSid is marked before the answer and forgotten when the router sees the
// answer fail or the vendor ends the request first. A copy of any other call is hung up.
func (s *Server) answerCallOnce(w http.ResponseWriter, r *http.Request, logger *slog.Logger, plans callPlans, sid, to string) {
	if s.callSids == nil {
		// Without Redis a copy cannot be told from a first call, so hang up rather than hand out the trunk's credentials twice.
		plans.hangUp(w, logger, "hung up a "+plans.vendor+" call: there is no Redis to answer each call once")
		return
	}
	if sid == "" || len(sid) > plans.sidLimit {
		plans.hangUp(w, logger, "hung up a "+plans.vendor+" call that names no CallSid, or one too long to mark")
		return
	}
	first, err := s.markCall(r.Context(), plans, sid)
	if err != nil {
		plans.hangUp(w, logger, "hung up a "+plans.vendor+" call: could not mark it answered", "error", err)
		return
	}
	if !first {
		plans.hangUp(w, logger, "hung up a "+plans.vendor+" call that was answered already")
		return
	}
	s.answerCall(w, r, logger, plans, to)
	// If the vendor hung up before the answer reached it, it may send the call again, and that copy must be answered.
	if err := http.NewResponseController(w).Flush(); err != nil || r.Context().Err() != nil {
		s.forgetCall(r.Context(), logger, plans, sid)
	}
}

// callKey is the Redis key that marks a call's CallSid as answered. The key holds only the
// CallSid, which names the call at the vendor and no customer.
func callKey(plans callPlans, sid string) string { return "phone:" + plans.vendor + ":call:" + sid }

// markCall marks the CallSid as answered for plans.answeredFor. It returns true when this request
// is the first to mark it, and false when a copy marked it before.
func (s *Server) markCall(ctx context.Context, plans callPlans, sid string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, callMarkTimeout)
	defer cancel()
	mark := s.callSids.B().Set().Key(callKey(plans, sid)).Value("1").Nx().Ex(plans.answeredFor).Build()
	err := s.callSids.Do(ctx, mark).Error()
	if rueidis.IsRedisNil(err) {
		return false, nil
	}
	return err == nil, err
}

// forgetCall removes the mark of a call whose answer the router failed to send, or whose request
// the vendor ended before the answer went out. It ignores the request's context, because the
// vendor may have hung up and so ended it.
func (s *Server) forgetCall(ctx context.Context, logger *slog.Logger, plans callPlans, sid string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callMarkTimeout)
	defer cancel()
	if err := s.callSids.Do(ctx, s.callSids.B().Del().Key(callKey(plans, sid)).Build()).Error(); err != nil {
		logger.Warn("could not forget a "+plans.vendor+" call whose answer did not reach "+plans.brand+"; its retry is hung up",
			"error", err)
		return
	}
	logger.Warn("the answer to a " + plans.vendor + " call did not reach " + plans.brand + "; its retry is answered")
}

// answerCall answers a vendor's signed call to the number to: it runs the checks a call to the
// number passes before it is answered (phone.Service.InboundBridge), then dials the number's
// trunk, or rejects or hangs up the call when one of them refuses it.
func (s *Server) answerCall(w http.ResponseWriter, r *http.Request, logger *slog.Logger, plans callPlans, to string) {
	if s.phone == nil {
		plans.hangUp(w, logger, "hung up a "+plans.vendor+" call: telephony is not configured", "to", to)
		return
	}

	bridge, err := s.phone.InboundBridge(r.Context(), plans.vendor, to)
	// InboundBridge notes the number's app once the number resolves, before it refuses one.
	logger = logger.With("app_id", activity.NotedCustomer(r.Context()))
	if errors.Is(err, phone.ErrNoSealer) {
		plans.hangUp(w, logger, "hung up a "+plans.vendor+" call: this router has no key to open trunk passwords: "+
			"set ROUTER_DEV_KEK (local), or ROUTER_AUTH_KEK_V1_WRAPPED with ROUTER_AUTH_KMS_KEY (hosted), then attach the number again", "to", to)
		return
	}
	if errors.Is(err, store.ErrNoNumber) {
		plans.hangUp(w, logger, "hung up a "+plans.vendor+" call to a number that is unknown, released or not attached", "to", to)
		return
	}
	// A refusal past InboundBridge, which noted the number's app, is answered 200 as the vendor
	// wants it; its code is noted for the activity record, which would count it answered.
	if errors.Is(err, phone.ErrSuspended) {
		noteRefusal(w, codeTelephonySuspended)
		plans.refuse(w, logger, "rejected a "+plans.vendor+" call to a number of an app whose telephony is suspended", "to", to)
		return
	}
	if answer, refused := moneyError(err); refused {
		noteRefusal(w, answer.Code)
		plans.refuse(w, logger, "rejected a "+plans.vendor+" call to a number of an organization that may not pay for it",
			"to", to, "code", answer.Code)
		return
	}
	// The caller hears nothing until the number's app attaches it again, so the hook is counted
	// refused under that app, with the code of the router's other hang-ups below.
	if errors.Is(err, store.ErrNoStoredBridge) {
		noteRefusal(w, internalError().Code)
		plans.hangUp(w, logger, "hung up a "+plans.vendor+" call to a number attached before its trunk was kept: "+
			"attach the number again", "to", to)
		return
	}
	// Any other failure of the router's own, such as a database error or a trunk password that KMS
	// cannot open, hangs up the call and is noted as an internal error. The webhook cannot ask the
	// caller to try again, so it does not answer 503 as an API route does for a key fault.
	if err != nil {
		noteRefusal(w, internalError().Code)
		plans.hangUp(w, logger, "hung up a "+plans.vendor+" call: could not find its trunk", "to", to, "error", err)
		return
	}
	plan, err := plans.renderDial(bridge)
	if err != nil {
		noteRefusal(w, internalError().Code)
		plans.hangUp(w, logger, "hung up a "+plans.vendor+" call: could not render its trunk", "to", to, "error", err)
		return
	}
	writePlan(w, logger, plan)
}

func (p callPlans) hangUp(w http.ResponseWriter, logger *slog.Logger, why string, attributes ...any) {
	logger.Warn(why, attributes...)
	writePlan(w, logger, p.renderHangup())
}

// refuse rejects a call without answering it, for a refusal the customer is billed nothing for.
// It is a warning all the same: the person calling the customer's number reached nobody.
func (p callPlans) refuse(w http.ResponseWriter, logger *slog.Logger, why string, attributes ...any) {
	logger.Warn(why, attributes...)
	writePlan(w, logger, p.renderReject())
}

func writePlan(w http.ResponseWriter, logger *slog.Logger, plan phone.Plan) {
	w.Header().Set("Content-Type", plan.ContentType)
	if _, err := w.Write(plan.Body); err != nil {
		logger.Error("could not serve a call plan", "error", err)
	}
}
