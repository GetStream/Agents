package controller

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reservedid"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

const createSessionOperation = "CreateSession"

var _ endpoint.Authorizer[*payload.CreateSessionInput] = CreateSession{}

// Authorize checks caller-dependent permissions for POST /v1/agents/sessions before input
// validation and Handle run.
func (CreateSession) Authorize(ctx context.Context, in *payload.CreateSessionInput) error {
	return AuthorizeCreateSession(ctx, &in.Body)
}

// AuthorizeCreateSession refuses a new session request for who its caller is: a backend acting
// for a user id Stream keeps for itself, or an end user's device naming who the agent is or
// whose memories it reads, otherwise than its credential allows. The router's own credentials
// act as that identity, so a device may ask for the default, or, for user_id, its own verified
// user id.
//
// Why: clients generated before the schema dropped its defaults (CHA-7262) fill them in for
// user_id and user_name, so a device sending exactly those is let through rather than refused.
func AuthorizeCreateSession(ctx context.Context, r *payload.CreateSessionRequest) error {
	if failure, refused := reservedid.RefuseActingFor(ctx, createSessionOperation); refused {
		return failure
	}
	if schema.Value(r.LegacyConversationId) != "" && !reqctx.KindFrom(ctx).Verified() {
		return payload.ErrAnonymousConversation
	}
	if reqctx.ServerSideFrom(ctx) {
		return nil
	}
	// An empty agent_id is the schema's default, which generated clients send, so only a
	// name is refused: a serverside tag would refuse the empty string too.
	if schema.Value(r.AgentId) != "" {
		return payload.ErrDeviceAgentID
	}
	if user := schema.Value(r.UserId); user != "" && user != session.DefaultUserID {
		caller := reqctx.CallerFrom(ctx).UserID
		if !reqctx.KindFrom(ctx).Verified() || caller == "" || user != caller {
			return payload.ErrDeviceAgentUser
		}
	}
	if name := schema.Value(r.UserName); name != "" && name != session.DefaultUserName {
		return payload.ErrDeviceAgentUserName
	}
	if r.Memory != nil && schema.Value(r.Memory.UserId) != "" {
		if !reqctx.KindFrom(ctx).Verified() {
			return payload.ErrAnonymousMemory
		}
		if *r.Memory.UserId != reqctx.CallerFrom(ctx).UserID {
			return payload.ErrDeviceMemoryUser
		}
	}
	return nil
}
