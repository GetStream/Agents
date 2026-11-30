package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	sessionpayload "github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/memory"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone/outcome"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/scheduling"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
	"github.com/danielgtaylor/huma/v2"
)

// createSessionFailure turns an error from creating a session into the answer createSession gives.
func (s *Server) createSessionFailure(ctx context.Context, customerID string, err error) error {
	if errors.Is(err, session.ErrSessionExists) {
		return conflict(err.Error())
	}
	if errors.Is(err, session.ErrNoAgentCallType) {
		return errNoAgentCallType
	}
	if unanswered, ok := errors.AsType[*session.CallUnansweredError](err); ok {
		return callUnanswered(unanswered.Outcome)
	}
	if errors.Is(err, streamapp.ErrDeploymentAppUnknown) {
		return err
	}
	s.logNotConfigured(ctx, customerID, err)
	// Everything that can go wrong here is the caller's spec, a provider that would not
	// start, or a refusal about money, and each is worth reading rather than a 500 with
	// the detail in a log the caller cannot see.
	return refusedRequest(refusalFor(ctx, err))
}

// logNotConfigured logs why a session was refused for a setting of this deployment, under the
// request id the caller is told to send: the session's error, which names the setting, and
// Stream's own answer for a Stream app that is missing or refuses its keys. The caller is
// answered in fixed words (refusedRequest).
func (s *Server) logNotConfigured(ctx context.Context, customerID string, err error) {
	if found, ok := errors.AsType[*session.UnkeptError](err); ok {
		s.logger.WarnContext(ctx, "a session that is not incognito has no Stream app to be kept in",
			"app_id", customerID, "request_id", RequestIDFrom(ctx), "error", err, "cause", found.Cause)
		return
	}
	if errors.Is(err, session.ErrNotConfigured) {
		s.logger.WarnContext(ctx, "a session lacks a setting of this deployment",
			"app_id", customerID, "request_id", RequestIDFrom(ctx), "error", err)
	}
}

// errUnkept is the answer for a session that is not incognito, on a deployment whose Stream app
// is missing or refuses its keys. The keys are the operator's, so the caller is not told which
// of the two it is: the log says (logNotConfigured).
var errUnkept = notConfigured("a session that is not incognito cannot be opened on this deployment: " +
	"open the session with incognito: true")

// errSessionNotConfigured is the answer for session.ErrNotConfigured, whose text names a
// setting of the deployment: the log has it (logNotConfigured).
var errSessionNotConfigured = notConfigured("this deployment is not set up for this session")

// unkeptAnswer is the answer for a session refused because the deployment's Stream app is
// missing or refuses its keys: a setting of the deployment rather than anything in the
// request, so not_configured, in words of our own. False for any other error.
func unkeptAnswer(err error) (APIError, bool) {
	for _, refusal := range []error{session.ErrNoStreamKeys, session.ErrStreamKeysRejected} {
		if errors.Is(err, refusal) {
			return errUnkept, true
		}
	}
	return APIError{}, false
}

// errConnectorSetupRefused is what a device is told when the agent config's connector bindings
// refuse its session. The full reason names the app's bindings and connectors.
var errConnectorSetupRefused = invalidRequest("This agent's setup does not allow this session. " +
	"Your app's developer can see the reason by creating the session from the app's server.")

// errConnectorAccountRefused is what a device is told when the session needs one of the end
// user's own accounts, and that account is not connected or has to be connected again. The
// full reason names the app's binding.
var errConnectorAccountRefused = invalidRequest("This agent uses an account you have not connected, or one you need to connect again. " +
	"Connect or reconnect the account, then start the session again.")

// refusalFor hides the reason a connector binding refused a session from an end user's device,
// since it names the app's bindings and connectors. A device whose own account needs connecting
// is told to connect it. A server-side caller and every other error get err unchanged.
func refusalFor(ctx context.Context, err error) error {
	switch {
	case ServerSideFrom(ctx):
		return err
	case errors.Is(err, session.ErrConnectorAccount):
		return errConnectorAccountRefused
	case errors.Is(err, session.ErrConnectorSetup):
		return errConnectorSetupRefused
	}
	return err
}

// rememberTimezone stores the zone a session was opened in as its user's zone, so what a
// task scheduled later runs at is the hour this user means. The latest explicit zone wins,
// a session that names none says nothing, and an incognito session speaks for nobody. Nor
// does an anonymous caller: the user id it goes by is a claim nobody checked (recordUser).
func (s *Server) rememberTimezone(ctx context.Context, customerID string, spec session.Spec) {
	if s.store == nil || spec.Timezone == "" || spec.Incognito || KindFrom(ctx) == auth.KindAnonymous {
		return
	}
	caller := CallerFrom(ctx)
	if caller.UserID == "" {
		return
	}
	kind := store.UserKindAuthenticated
	if KindFrom(ctx) == auth.KindGuest {
		kind = store.UserKindGuest
	}
	if err := s.store.Users.SetTimezone(ctx, customerID, caller.UserID, kind, spec.Timezone); err != nil {
		s.logger.Error("could not store the user's timezone", "user", caller.UserID, "error", err)
	}
}

// callUnanswered refuses a phone session whose placed call already ended, nobody having
// answered; ended is how.
func callUnanswered(ended outcome.Outcome) APIError {
	return APIError{Type: ErrorTypeConflict, Code: codeCallUnanswered,
		Message: "the call ended without an answer: " + string(ended)}
}

// errDeviceMemoryUser refuses an end user's device naming whose memories the session reads.
var errDeviceMemoryUser = forbidden("memory.user_id is sent server-side unless it is the caller's own " +
	"user id: a session reads and writes the memories of the user it names")

// errAnonymousMemory refuses memory to a caller whose user id nobody checked.
var errAnonymousMemory = forbidden("memory needs a signed-in user: an anonymous caller's name is a claim " +
	"nobody checked, so the memories kept under it could be anyone's")

// keyDeviceAgent gives an end user's device's voice session an agent id nobody chose.
//
// Why: a voice session that names no agent id is keyed under its call id, which is its session
// id, and a device picks that. The agent id is the Chat user the conversation is created by
// and written as, which a device may not choose (errDeviceAgentID). A text session is given a
// fresh one already. One that carries on a conversation is left as it is: opening that
// conversation refuses an agent id other than the one it was kept under.
func keyDeviceAgent(ctx context.Context, spec *session.Spec) {
	if ServerSideFrom(ctx) || spec.Text || spec.AgentID != "" || spec.ConversationID != "" {
		return
	}
	spec.AgentID = session.NewAgentID()
}

// errDeviceAgentUser refuses an end user's device naming the user the agent joins and writes as.
var errDeviceAgentUser = forbidden("user_id is sent server-side unless it is the default " +
	session.DefaultUserID + " or the caller's own user id: the agent joins the call and writes " +
	"Chat messages as the user it names, which a device may not choose for somebody else")

// errDeviceAgentUserName refuses an end user's device naming the agent's display name.
var errDeviceAgentUserName = forbidden("user_name is sent server-side unless it is the default " +
	session.DefaultUserName + ": it is stored as the name of the Chat user the agent writes as, " +
	"which a device may not rename")

// errDeviceAgentID refuses an agent id named by an end user's device.
var errDeviceAgentID = forbidden("agent_id is sent server-side: the agent's Chat messages and the " +
	"channel it keeps are written as it, which a device may not choose")

// errAnonymousConversation refuses conversation_id to a caller whose user id nobody checked.
var errAnonymousConversation = forbidden("conversation_id needs a verified caller: an anonymous caller " +
	"carries its conversation on by its session id")

func init() {
	sessionpayload.CreateSessionProblems = sessionProblems
}

// sessionProblems is what is wrong with the request, as the caller is told it. A device's request
// that names who the agent is, or whose memories to read, in a way its credential does not
// allow is refused alone with the 403 that says so, and a caller acting for a user Stream
// keeps for itself is refused alone too. Otherwise it is every field that is wrong.
func sessionProblems(ctx context.Context, r *CreateSessionRequest, prefix *huma.PathBuffer) []error {
	if failure, refused := refuseReservedActingFor(ctx, "CreateSession"); refused {
		return []error{failure}
	}
	if failure, refused := refuseDeviceIdentity(ctx, r); refused {
		return []error{failure}
	}
	var problems []error
	// The same rules as createAuthorization's, since it is the same attempt that seals it.
	if returnURL := value(r.ReturnUrl); returnURL != "" {
		if err := checkReturnURL(returnURL); err != nil {
			problems = append(problems, invalid(prefix, "return_url", err.Error(), nil))
		}
	}
	if plan := r.Phone; plan != nil && plan.Voicemail != nil &&
		plan.Voicemail.Action == VoicemailActionLeaveMessage && strings.TrimSpace(value(plan.Voicemail.Message)) == "" {
		problems = append(problems, invalid(prefix, "phone.voicemail.message", "is required to leave a message", nil))
	}
	if team := r.Team; team != nil {
		if err := usage.CheckTeam(*team); err != nil {
			problems = append(problems, invalid(prefix, "team",
				fmt.Sprintf("is not 1 to %d letters, digits, _ . and -", usage.MaxTeamLength), *team))
		} else if signed := routing.AttributionFrom(ctx).Team(); signed != "" && signed != *team {
			problems = append(problems, invalid(prefix, "team",
				fmt.Sprintf("is not the team %q the token was signed for, which the session is counted under", signed), *team))
		}
	}
	for _, named := range [][2]string{
		{"user_id", value(r.UserId)}, {"agent_id", value(r.AgentId)}, {"memory.user_id", memoryUserID(r.Memory)},
	} {
		if problem := reservedUserIDProblem(prefix, named[0], named[1]); problem != nil {
			problems = append(problems, problem)
		}
	}
	if r.Memory != nil && r.Memory.Filter != nil {
		for _, label := range slices.Sorted(maps.Keys(*r.Memory.Filter)) {
			if memory.Reserved(label) {
				problems = append(problems, invalid(prefix, "memory.filter", "may not name "+label+", which the router writes", nil))
			}
		}
	}
	if problem := reservedUserIDProblem(prefix, "call.id", callAgentID(*r)); problem != nil && reservedIDsApply(ctx, "CreateSession") {
		problems = append(problems, problem)
	}
	// A zone nobody knows is refused where it is named, rather than at the first task
	// that would have run in it. It has a code of its own, so it is answered as it is.
	if zone := value(r.Timezone); zone != "" {
		if _, err := scheduling.LoadZone(zone); err != nil {
			return append(problems, invalidTimezone("timezone: "+err.Error()))
		}
	}
	return problems
}

// refuseDeviceIdentity reports the failure a new session is refused with when an end user's
// device names who the agent is or whose memories it reads, otherwise than its credential
// allows. The router's own credentials act as that identity, so a device may ask for the
// default, or, for user_id, its own verified user id.
//
// Why: clients generated before the schema dropped its defaults (CHA-7262) fill them in for
// user_id and user_name, so a device sending exactly those is let through rather than refused.
func refuseDeviceIdentity(ctx context.Context, r *CreateSessionRequest) (APIError, bool) {
	if value(r.LegacyConversationId) != "" && !KindFrom(ctx).Verified() {
		return errAnonymousConversation, true
	}
	if ServerSideFrom(ctx) {
		return APIError{}, false
	}
	// An empty agent_id is the schema's default, which generated clients send, so only a
	// name is refused: a serverside tag would refuse the empty string too.
	if value(r.AgentId) != "" {
		return errDeviceAgentID, true
	}
	if user := value(r.UserId); user != "" && user != session.DefaultUserID {
		caller := CallerFrom(ctx).UserID
		if !KindFrom(ctx).Verified() || caller == "" || user != caller {
			return errDeviceAgentUser, true
		}
	}
	if name := value(r.UserName); name != "" && name != session.DefaultUserName {
		return errDeviceAgentUserName, true
	}
	if r.Memory != nil && value(r.Memory.UserId) != "" {
		if !KindFrom(ctx).Verified() {
			return errAnonymousMemory, true
		}
		if *r.Memory.UserId != CallerFrom(ctx).UserID {
			return errDeviceMemoryUser, true
		}
	}
	return APIError{}, false
}

// refuseSessionRequest reports the failure a new session's request is refused with before
// anything is made for it. The session socket calls it for its first frame; an HTTP request
// is refused by Huma, from the same Resolve and the same serverside tags, so a request one
// of them refuses the other refuses too, with the same error.
func refuseSessionRequest(ctx context.Context, request CreateSessionRequest) (APIError, bool) {
	if failure, refused := refuseServerSideFields(ctx, &request); refused {
		return failure, true
	}
	var prefix huma.PathBuffer
	prefix.Push("body")
	if problems := sessionProblems(ctx, &request, &prefix); len(problems) > 0 {
		return validationRefusal(problems), true
	}
	return APIError{}, false
}

// errCallWithoutVoice refuses a call named for a session held in writing.
var errCallWithoutVoice = invalidRequest("call needs start_voice: a session held in writing is on no call")

// errCallWithPhone refuses a call named for a phone session, which is on its own call.
var errCallWithPhone = invalidRequest("call cannot be given with phone: a phone session is on its own call, agent:<session id>")

// errCallInAnotherApp refuses a call another Stream app holds than the one the session acts
// in: the agent would join a call of the same name in its own app, where nobody is.
var errCallInAnotherApp = invalidRequest("the call is in another Stream app than the one this session acts in")

// errCallInSharedApp refuses a call named by a session that acts in a Stream app shared with
// other customers: every customer's calls are in that app, so a named call could be anyone's.
var errCallInSharedApp = forbidden("call can be named only by a session that acts in the customer's own " +
	"Stream app: this one acts in an app shared with other customers, whose calls are not this customer's to join")

// refuseCall is the failure a new session naming a call is refused with, or nil. The session
// acts in the app the call is pinned to (callPinApp, as the manager resolves it), so the call
// is refused only when another session runs it in a different app.
func (s *Server) refuseCall(ctx context.Context, customerID string, request CreateSessionRequest) error {
	if request.Call == nil {
		return nil
	}
	if request.Phone != nil {
		return errCallWithPhone
	}
	if !value(request.StartVoice) {
		return errCallWithoutVoice
	}
	acting, err := s.callPinApp(ctx, customerID, request.Call.Type, request.Call.Id)
	if err != nil {
		return err
	}
	return s.refuseCallOutside(ctx, customerID, *request.Call, acting)
}

// refuseCallOutside refuses a call that callApp places in another Stream app than acting,
// or any call when acting is not the customer's own app.
func (s *Server) refuseCallOutside(ctx context.Context, customerID string, call SessionCall, acting int64) error {
	app, err := s.callApp(ctx, customerID, call.Type, call.Id)
	if err != nil {
		return err
	}
	if app != acting {
		return errCallInAnotherApp
	}
	if !s.ownApp(customerID, acting) {
		return errCallInSharedApp
	}
	return nil
}

// ownApp reports whether app is the customer's own Stream app (streamapp.Own).
func (s *Server) ownApp(customerID string, app int64) bool {
	var deployment int64
	if s.stream != nil {
		deployment = s.stream.DeploymentApp()
	}
	return streamapp.Own(customerID, app, deployment)
}

// callAgentID is the call id a voice session is keyed under as its agent id, when it names no
// agent id of its own (Spec.KeyedAgentID), and empty otherwise.
func callAgentID(request CreateSessionRequest) string {
	if request.Call == nil || value(request.AgentId) != "" {
		return ""
	}
	return request.Call.Id
}

// memoryUserID is the user id a session's memory names, empty when it names none.
func memoryUserID(memory *SessionMemory) string {
	if memory == nil {
		return ""
	}
	return value(memory.UserId)
}
