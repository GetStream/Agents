package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reservedid"
	sessionpayload "github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

// deviceAsking is an end user's device of the given kind, going by userID.
func deviceAsking(kind auth.Kind, userID string) context.Context {
	ctx := reqctx.WithKind(context.Background(), kind)
	return routing.WithCaller(ctx, routing.Caller{UserID: userID})
}

// refusedAlike asks for a session with body as ctx's caller over HTTP and on the socket's first frame, requires
// both to answer the same, and returns that answer. A request both let through is answered ErrNoSessions over
// HTTP, since the router has no sessions, and is returned as the zero APIError.
func refusedAlike(t *testing.T, ctx context.Context, body string) APIError {
	t.Helper()
	status, answered := sessionCreatedAs(t, ctx, body)
	_, failure, refused, malformed := decodeSocketSession(ctx, json.RawMessage(body))
	require.False(t, malformed, body)
	if !refused {
		require.Equal(t, apierr.ErrNoSessions.Code, answered.Error.Code, "only the socket let %s through", body)
		return APIError{}
	}
	require.Equal(t, failure.Status(), status, body)
	require.Equal(t, failure.Code, answered.Error.Code, body)
	require.Equal(t, failure.Message, answered.Error.Message, body)
	return failure
}

func TestADeviceMayNotNameWhoTheAgentIs(t *testing.T) {
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest, auth.KindAnonymous} {
		for field, body := range map[string]string{
			"user_id":   `{"user_id":"alice"}`,
			"user_name": `{"user_name":"Your Bank"}`,
			"agent_id":  `{"agent_id":"support"}`,
		} {
			require.Equal(t, deviceRefusal(field), refusedAlike(t, deviceAsking(kind, "alice"), body), "%s %s", kind, field)
		}
	}
}

// A device that names who the agent is in several fields is told of each of them.
func TestADeviceNamingTheAgentInSeveralFieldsIsToldOfEachField(t *testing.T) {
	failure := refusedAlike(t, deviceAsking(auth.KindAuthenticated, "alice"),
		`{"user_id":"alice","user_name":"Your Bank","agent_id":"support"}`)

	require.Equal(t, codeServerSideOnly, failure.Code)
	require.Equal(t, deviceRefusal("agent_id").Message+"; "+deviceRefusal("user_id").Message+"; "+
		deviceRefusal("user_name").Message, failure.Message)
}

// The Swift SDK v0.7.1 sends the default user_id and user_name on every new session, so a device that sends
// exactly those is let through. Any other value, and agent_id even when empty, is still refused.
func TestADeviceSendingTheDefaultAgentIdentityIsLetThrough(t *testing.T) {
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest, auth.KindAnonymous} {
		ctx := deviceAsking(kind, "alice")
		require.Zero(t, refusedAlike(t, ctx, `{"user_id":"`+session.DefaultUserID+`","user_name":"`+session.DefaultUserName+`"}`), kind)
		require.Equal(t, deviceRefusal("user_name"),
			refusedAlike(t, ctx, `{"user_id":"`+session.DefaultUserID+`","user_name":"Other"}`), kind)
		require.Equal(t, deviceRefusal("user_id"),
			refusedAlike(t, ctx, `{"user_id":"other","user_name":"`+session.DefaultUserName+`"}`), kind)
		require.Equal(t, deviceRefusal("agent_id"),
			refusedAlike(t, ctx, `{"user_id":"`+session.DefaultUserID+`","agent_id":""}`), kind)
	}
}

func TestABackendNamesAnyAgentIdentity(t *testing.T) {
	require.Zero(t, refusedAlike(t, backendAsking(), `{"user_id":"support-bot","user_name":"Support","agent_id":"support"}`))
}

// An anonymous caller goes by a name nobody checked, so a conversation it names could be anybody's.
func TestAnAnonymousCallerMayNotNameAConversation(t *testing.T) {
	require.Equal(t, sessionpayload.ErrAnonymousConversation,
		refusedAlike(t, deviceAsking(auth.KindAnonymous, "bob"), `{"conversation_id":"agent:held"}`))
}

func TestAVerifiedCallerMayNameAConversation(t *testing.T) {
	for name, ctx := range map[string]context.Context{
		"authenticated": deviceAsking(auth.KindAuthenticated, "alice"),
		"guest":         deviceAsking(auth.KindGuest, "alice"),
		"backend":       reqctx.WithKind(backendAsking(), auth.KindServer),
	} {
		require.Zero(t, refusedAlike(t, ctx, `{"conversation_id":"agent:held"}`), name)
	}
}

// Who the caller is decides first, so a caller who fixes the field is not then told it may not ask at all.
func TestAnAnonymousConversationIsRefusedBeforeAWrongField(t *testing.T) {
	require.Equal(t, sessionpayload.ErrAnonymousConversation, refusedAlike(t, deviceAsking(auth.KindAnonymous, "bob"),
		`{"conversation_id":"agent:held","return_url":"ftp://example.com"}`))
}

func TestABackendActingForAReservedUserIdIsRefusedBeforeAWrongField(t *testing.T) {
	t.Setenv(reservedid.Switch.Env, "true")

	failure := refusedAlike(t, actingFor("!anon"), `{"return_url":"ftp://example.com"}`)

	require.Equal(t, "the user acted for (X-Stream-User-Id or ?user_id=) may not start with !: Stream keeps those user ids for itself",
		failure.Message)
}

// A session reads and writes the memories of the user it names, so a device may name only its own. It is told so
// before a wrong field, as it was when a separate step checked the caller.
func TestADeviceMayNotNameAnotherUsersMemories(t *testing.T) {
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest} {
		for _, body := range []string{
			`{"memory":{"user_id":"bob"}}`,
			`{"memory":{"user_id":"bob"},"return_url":"ftp://example.com"}`,
		} {
			require.Equal(t, sessionpayload.ErrDeviceMemoryUser, refusedAlike(t, deviceAsking(kind, "alice"), body), "%s %s", kind, body)
		}
		require.Zero(t, refusedAlike(t, deviceAsking(kind, "alice"), `{"memory":{"user_id":"alice"}}`), kind)
	}
}

// An anonymous caller's name is a claim nobody checked, so it may name no memories, its own included.
func TestAnAnonymousCallerMayNotNameMemories(t *testing.T) {
	for _, body := range []string{
		`{"memory":{"user_id":"bob"}}`,
		`{"memory":{"user_id":"bob"},"return_url":"ftp://example.com"}`,
	} {
		require.Equal(t, sessionpayload.ErrAnonymousMemory, refusedAlike(t, deviceAsking(auth.KindAnonymous, "bob"), body), body)
	}
}

// A memory that names no user id reads nobody's memories, so any device may send its app id and filter.
func TestADeviceSendingMemoryWithoutAUserIdIsLetThrough(t *testing.T) {
	sent := CreateSessionRequest{Memory: &SessionMemory{AppId: new("web"), Filter: &map[string]string{"company": "acme"}}}
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest, auth.KindAnonymous} {
		_, refused := refuseSessionRequest(deviceAsking(kind, "alice"), sent)

		require.False(t, refused, string(kind))
	}
}

// A device's voice session is keyed under its call id, which is the session id it chose, so it
// is given an agent id nobody chose instead.
func TestADevicesVoiceSessionIsNotKeyedUnderTheIdItChose(t *testing.T) {
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest, auth.KindAnonymous} {
		spec := session.Spec{ID: "bob"}
		keyDeviceAgent(deviceAsking(kind, "alice"), &spec)

		require.NotEmpty(t, spec.AgentID, string(kind))
		require.NotEqual(t, "bob", spec.AgentID, string(kind))
	}
}

// Two sessions under one agent id would write to one Chat channel.
func TestADevicesVoiceSessionsAreEachGivenAnAgentIdOfTheirOwn(t *testing.T) {
	first, second := session.Spec{ID: "bob"}, session.Spec{ID: "bob"}
	keyDeviceAgent(deviceAsking(auth.KindAuthenticated, "alice"), &first)
	keyDeviceAgent(deviceAsking(auth.KindAuthenticated, "alice"), &second)

	require.NotEqual(t, first.AgentID, second.AgentID)
}

// A device that names no user is still a device, so the user id does not tell one from a backend.
func TestADeviceThatNamesNoUserIsGivenAnAgentIdToo(t *testing.T) {
	spec := session.Spec{ID: "bob"}
	keyDeviceAgent(deviceAsking(auth.KindAnonymous, ""), &spec)

	require.NotEmpty(t, spec.AgentID)
	require.NotEqual(t, "bob", spec.AgentID)
}

func TestABackendsVoiceSessionIsStillKeyedUnderItsCall(t *testing.T) {
	for name, ctx := range map[string]context.Context{
		"for itself": backendAsking(),
		"for a user": routing.WithCaller(backendAsking(), routing.Caller{UserID: "alice"}),
	} {
		spec := session.Spec{ID: "bob"}
		keyDeviceAgent(ctx, &spec)

		require.Empty(t, spec.AgentID, name+": Normalize keys it under its call id")
	}
}

// A text session gets a fresh agent id from Normalize, and a resumed one its conversation's.
func TestADevicesTextOrResumedSessionKeepsItsAgentIDUnset(t *testing.T) {
	for name, spec := range map[string]session.Spec{
		"text":    {ID: "bob", Text: true},
		"resumed": {ID: "bob", ConversationID: "agent:mine"},
	} {
		keyDeviceAgent(deviceAsking(auth.KindAuthenticated, "alice"), &spec)

		require.Empty(t, spec.AgentID, name)
	}
}
