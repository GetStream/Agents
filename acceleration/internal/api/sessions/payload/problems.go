package payload

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/fielderr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reservedid"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/returnurl"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/memory"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/scheduling"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// ErrDeviceMemoryUser refuses an end user's device naming whose memories the session reads.
var ErrDeviceMemoryUser = apierr.Forbidden("memory.user_id is sent server-side unless it is the caller's own " +
	"user id: a session reads and writes the memories of the user it names")

// ErrAnonymousMemory refuses memory to a caller whose user id nobody checked.
var ErrAnonymousMemory = apierr.Forbidden("memory needs a signed-in user: an anonymous caller's name is a claim " +
	"nobody checked, so the memories kept under it could be anyone's")

// ErrDeviceAgentUser refuses an end user's device naming the user the agent joins and writes as.
var ErrDeviceAgentUser = apierr.Forbidden("user_id is sent server-side unless it is the default " +
	session.DefaultUserID + " or the caller's own user id: the agent joins the call and writes " +
	"Chat messages as the user it names, which a device may not choose for somebody else")

// ErrDeviceAgentUserName refuses an end user's device naming the agent's display name.
var ErrDeviceAgentUserName = apierr.Forbidden("user_name is sent server-side unless it is the default " +
	session.DefaultUserName + ": it is stored as the name of the Chat user the agent writes as, " +
	"which a device may not rename")

// ErrDeviceAgentID refuses an agent id named by an end user's device.
var ErrDeviceAgentID = apierr.Forbidden("agent_id is sent server-side: the agent's Chat messages and the " +
	"channel it keeps are written as it, which a device may not choose")

// ErrAnonymousConversation refuses conversation_id to a caller whose user id nobody checked.
var ErrAnonymousConversation = apierr.Forbidden("conversation_id needs a verified caller: an anonymous caller " +
	"carries its conversation on by its session id")

// createSessionOperation is the endpoint name the reserved user id switch logs for createSession.
const createSessionOperation = "CreateSession"

// teamField is where a refusal of the request's team points.
const teamField = "team"

// Problems is what is wrong with the request, as the caller is told it. A device's request
// that names who the agent is, or whose memories to read, in a way its credential does not
// allow is refused alone with the 403 that says so, and a caller acting for a user Stream
// keeps for itself is refused alone too. Otherwise it is every field that is wrong.
func (r *CreateSessionRequest) Problems(ctx context.Context, prefix *huma.PathBuffer) []error {
	return r.problemsAfter(ctx, prefix, nil)
}

// problemsAfter is Problems with the problems already found listed first. A refusal that is
// answered alone drops them.
func (r *CreateSessionRequest) problemsAfter(ctx context.Context, prefix *huma.PathBuffer, found []error) []error {
	if failure, refused := reservedid.RefuseActingFor(ctx, createSessionOperation); refused {
		return []error{failure}
	}
	if failure, refused := refuseDeviceIdentity(ctx, r); refused {
		return []error{failure}
	}
	problems := found
	// The same rules as createAuthorization's, since it is the same attempt that seals it.
	if returnURL := schema.Value(r.ReturnUrl); returnURL != "" {
		if err := returnurl.Check(returnURL); err != nil {
			problems = append(problems, fielderr.Invalid(prefix, "return_url", err.Error(), nil))
		}
	}
	if plan := r.Phone; plan != nil && plan.Voicemail != nil &&
		plan.Voicemail.Action == VoicemailActionLeaveMessage && strings.TrimSpace(schema.Value(plan.Voicemail.Message)) == "" {
		problems = append(problems, fielderr.Invalid(prefix, "phone.voicemail.message", "is required to leave a message", nil))
	}
	if team := r.Team; team != nil {
		if err := usage.CheckTeam(*team); err != nil {
			problems = append(problems, fielderr.Invalid(prefix, teamField,
				fmt.Sprintf("is not 1 to %d letters, digits, _ . and -", usage.MaxTeamLength), *team))
		} else if signed := routing.AttributionFrom(ctx).Team(); signed != "" && signed != *team {
			problems = append(problems, fielderr.Invalid(prefix, teamField,
				fmt.Sprintf("is not the team %q the token was signed for, which the session is counted under", signed), *team))
		}
	}
	for _, named := range [][2]string{
		{"user_id", schema.Value(r.UserId)}, {"agent_id", schema.Value(r.AgentId)}, {"memory.user_id", memoryUserID(r.Memory)},
	} {
		if problem := reservedid.Problem(prefix, named[0], named[1]); problem != nil {
			problems = append(problems, problem)
		}
	}
	if r.Memory != nil && r.Memory.Filter != nil {
		for _, label := range slices.Sorted(maps.Keys(*r.Memory.Filter)) {
			if memory.Reserved(label) {
				problems = append(problems, fielderr.Invalid(prefix, "memory.filter", "may not name "+label+", which the router writes", nil))
			}
		}
	}
	if problem := reservedid.Problem(prefix, "call.id", callAgentID(*r)); problem != nil && reservedid.Applies(ctx, createSessionOperation) {
		problems = append(problems, problem)
	}
	// A zone nobody knows is refused where it is named, rather than at the first task
	// that would have run in it. It has a code of its own, so it is answered as it is.
	if zone := schema.Value(r.Timezone); zone != "" {
		if _, err := scheduling.LoadZone(zone); err != nil {
			return append(problems, apierr.InvalidTimezone("timezone: "+err.Error()))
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
func refuseDeviceIdentity(ctx context.Context, r *CreateSessionRequest) (apierr.APIError, bool) {
	if schema.Value(r.LegacyConversationId) != "" && !reqctx.KindFrom(ctx).Verified() {
		return ErrAnonymousConversation, true
	}
	if reqctx.ServerSideFrom(ctx) {
		return apierr.APIError{}, false
	}
	// An empty agent_id is the schema's default, which generated clients send, so only a
	// name is refused: a serverside tag would refuse the empty string too.
	if schema.Value(r.AgentId) != "" {
		return ErrDeviceAgentID, true
	}
	if user := schema.Value(r.UserId); user != "" && user != session.DefaultUserID {
		caller := reqctx.CallerFrom(ctx).UserID
		if !reqctx.KindFrom(ctx).Verified() || caller == "" || user != caller {
			return ErrDeviceAgentUser, true
		}
	}
	if name := schema.Value(r.UserName); name != "" && name != session.DefaultUserName {
		return ErrDeviceAgentUserName, true
	}
	if r.Memory != nil && schema.Value(r.Memory.UserId) != "" {
		if !reqctx.KindFrom(ctx).Verified() {
			return ErrAnonymousMemory, true
		}
		if *r.Memory.UserId != reqctx.CallerFrom(ctx).UserID {
			return ErrDeviceMemoryUser, true
		}
	}
	return apierr.APIError{}, false
}

// callProblems lists what is wrong with the call in a backend's request, which only POST
// /v1/agents/sessions checks: the session socket takes no call, so it answers a call as it did
// before these rules. It skips a device's request, because a
// device may not send call at all and Huma runs Resolve before the server-side field check: the device should get
// that check's 403, not advice on how to fix the call.
func callProblems(ctx context.Context, r *CreateSessionRequest, prefix *huma.PathBuffer) []error {
	if r.Call == nil || !reqctx.ServerSideFrom(ctx) {
		return nil
	}
	var problem string
	switch {
	case r.Phone != nil:
		problem = "cannot be sent with phone: leave call out of a phone session"
	case !schema.Value(r.StartVoice):
		problem = "needs start_voice set to true"
	default:
		return nil
	}
	return []error{fielderr.Invalid(prefix, "call", problem, nil)}
}

// callAgentID is the call id a voice session is keyed under as its agent id, when it names no
// agent id of its own (Spec.KeyedAgentID), and empty otherwise.
func callAgentID(request CreateSessionRequest) string {
	if request.Call == nil || schema.Value(request.AgentId) != "" {
		return ""
	}
	return request.Call.Id
}

// memoryUserID is the user id a session's memory names, empty when it names none.
func memoryUserID(memory *SessionMemory) string {
	if memory == nil {
		return ""
	}
	return schema.Value(memory.UserId)
}
