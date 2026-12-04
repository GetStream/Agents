package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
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

func TestADeviceMayNotNameAnotherUserForTheAgentToJoinAndWriteAs(t *testing.T) {
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest, auth.KindAnonymous} {
		failure, refused := refuseSessionRequest(deviceAsking(kind, "alice"), CreateSessionRequest{UserId: new("bob")})

		require.True(t, refused, string(kind))
		require.Equal(t, sessionpayload.ErrDeviceAgentUser, failure, string(kind))
	}
}

func TestAnAnonymousCallerMayNotNameItsOwnClaimedIdForTheAgent(t *testing.T) {
	failure, refused := refuseSessionRequest(deviceAsking(auth.KindAnonymous, "bob"), CreateSessionRequest{UserId: new("bob")})

	require.True(t, refused, "an anonymous caller's name is a claim nobody checked")
	require.Equal(t, sessionpayload.ErrDeviceAgentUser, failure)
}

func TestASignedInDeviceMayNameItsOwnUserIdForTheAgent(t *testing.T) {
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest} {
		_, refused := refuseSessionRequest(deviceAsking(kind, "alice"), CreateSessionRequest{UserId: new("alice")})

		require.False(t, refused, string(kind))
	}
}

func TestADeviceMayNotNameTheAgentsId(t *testing.T) {
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest, auth.KindAnonymous} {
		failure, refused := refuseSessionRequest(deviceAsking(kind, "alice"), CreateSessionRequest{AgentId: new("alice")})

		require.True(t, refused, string(kind))
		require.Equal(t, sessionpayload.ErrDeviceAgentID, failure, string(kind))
	}
}

func TestADeviceMayNotRenameTheAgentsChatUser(t *testing.T) {
	failure, refused := refuseSessionRequest(deviceAsking(auth.KindAuthenticated, "alice"),
		CreateSessionRequest{UserName: new("Your Bank")})

	require.True(t, refused)
	require.Equal(t, sessionpayload.ErrDeviceAgentUserName, failure)
}

// Generated clients fill in the schema defaults, so a device that sends them is let through.
func TestADeviceSendingTheDefaultAgentIdentityIsLetThrough(t *testing.T) {
	sent := CreateSessionRequest{
		UserId: new(session.DefaultUserID), UserName: new(session.DefaultUserName), AgentId: new(""),
	}
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest, auth.KindAnonymous} {
		_, refused := refuseSessionRequest(deviceAsking(kind, "alice"), sent)

		require.False(t, refused, string(kind))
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

func TestABackendNamesAnyAgentIdentity(t *testing.T) {
	_, refused := refuseSessionRequest(backendAsking(),
		CreateSessionRequest{UserId: new("support-bot"), UserName: new("Support"), AgentId: new("support")})

	require.False(t, refused)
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
