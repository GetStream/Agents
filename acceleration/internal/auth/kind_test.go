package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

// keyedAuth is the api_key authenticator of one app, and the key and secret that reach it.
func keyedAuth(t *testing.T, app App) (Authenticator, string, string) {
	t.Helper()
	keyID, secret := mustCredential(t)
	app.Secret = secret
	a, err := New(Options{Mode: APIKey, Lookup: func(_ context.Context, key string) (App, error) {
		if key != keyID {
			return App{}, ErrUnauthenticated
		}
		return app, nil
	}})
	require.NoError(t, err)
	return a, keyID, secret
}

// signedRequest is a request that holds a token signed with secret, saying exactly the claims given.
func signedRequest(t *testing.T, keyID, secret string, claims jwt.MapClaims) *http.Request {
	t.Helper()
	if _, has := claims["exp"]; !has {
		claims["exp"] = time.Now().Add(time.Hour).Unix()
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodGet, "/v1/agents/sessions?api_key="+keyID, nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	return r
}

// A token a Stream SDK signs says no kind. Each row is a token whose caller must be read as the
// weakest thing it can be: a guest never becomes an account, and nothing but a token that says
// kind: server is a server.
func TestAnAPIKeyTokenThatSaysNoKindIsReadAsTheWeakestCallerItCouldBe(t *testing.T) {
	a, keyID, secret := keyedAuth(t, App{AppID: "app-1", OrganizationID: "org-1"})

	for _, row := range []struct {
		name   string
		claims jwt.MapClaims
		kind   Kind
		user   string
	}{
		{"a user", jwt.MapClaims{"user_id": "alice"}, KindAuthenticated, "alice"},
		{"a user with another role", jwt.MapClaims{"user_id": "alice", "role": "admin"}, KindAuthenticated, "alice"},
		{"a guest by role", jwt.MapClaims{"user_id": "g1", "role": "guest"}, KindGuest, "g1"},
		{"a guest by role in other letters", jwt.MapClaims{"user_id": "g1", "role": " Guest "}, KindGuest, "g1"},
		{"a server token of Stream", jwt.MapClaims{"server": true}, KindAnonymous, ""},
		{"a server token naming a user", jwt.MapClaims{"server": true, "user_id": "alice"}, KindAuthenticated, "alice"},
		{"a token naming nobody", jwt.MapClaims{}, KindAnonymous, ""},
		{"a null kind", jwt.MapClaims{"kind": nil, "user_id": "alice"}, KindAuthenticated, "alice"},
		{"a Chat guest's id in a token that expires", jwt.MapClaims{"user_id": chatGuestID}, KindAuthenticated, chatGuestID},
	} {
		t.Run(row.name, func(t *testing.T) {
			principal, err := a.Authenticate(context.Background(), signedRequest(t, keyID, secret, row.claims))

			require.NoError(t, err)
			require.Equal(t, row.kind, principal.Kind)
			require.Equal(t, row.user, principal.UserID)
			require.False(t, principal.ServerSide)
		})
	}
}

// chatGuestID is an id of the shape Stream Chat's guest endpoint gives a guest.
const chatGuestID = "guest-3f2504e0-4f89-11d3-9a0c-0305e82c3301-alice"

// Stream Chat's guest endpoint needs no credential and signs, with the app's secret, a token that
// says no kind and has no expiry. If the router read it like any token that names a user, the guest
// would get the permissions of a signed-in user.
func TestAChatGuestTokenWithNoExpiryIsRefused(t *testing.T) {
	a, keyID, secret := keyedAuth(t, App{AppID: "app-1", OrganizationID: "org-1"})

	for name, exp := range map[string]any{"no exp": absent{}, "exp 0": 0, "exp null": nil} {
		t.Run(name, func(t *testing.T) {
			claims := jwt.MapClaims{"user_id": chatGuestID, "iat": time.Now().Unix()}
			if _, left := exp.(absent); !left {
				claims["exp"] = exp
			}
			tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
			require.NoError(t, err)
			r := httptest.NewRequest(http.MethodGet, "/v1/agents/sessions?api_key="+keyID, nil)
			r.Header.Set("Authorization", "Bearer "+tok)

			_, err = a.Authenticate(context.Background(), r)

			require.ErrorIs(t, err, ErrUnauthenticated)
		})
	}
}

// absent marks a claim the token leaves out.
type absent struct{}

// The kind a token says is the kind it is, and one that is not a kind is refused.
func TestAnAPIKeyTokenThatSaysAnInvalidKindIsRefused(t *testing.T) {
	a, keyID, secret := keyedAuth(t, App{AppID: "app-1"})

	for _, row := range []struct {
		name string
		kind any
	}{
		{"an unknown word", "admin"},
		{"nothing", ""},
		{"spaces", "  "},
		{"a number", 1},
		{"a list", []string{"server"}},
		{"a different case", "Server"},
	} {
		t.Run(row.name, func(t *testing.T) {
			_, err := a.Authenticate(context.Background(),
				signedRequest(t, keyID, secret, jwt.MapClaims{"kind": row.kind, "user_id": "alice"}))

			require.ErrorIs(t, err, ErrUnauthenticated)
		})
	}
}

// The proxy writes the kind of every token it signs, so one that says none is not read as
// anything.
func TestAProxyTokenThatSaysNoKindIsRefused(t *testing.T) {
	a, err := New(Options{Mode: Proxy, SigningKeys: mustKeys(t, "v1:"+testKeyOne)})
	require.NoError(t, err)

	for name, claims := range map[string]jwt.MapClaims{
		"naming a user": {"user_id": "alice", "app_id": "app-1"},
		"naming nobody": {"app_id": "app-1"},
		"a guest role":  {"user_id": "alice", "app_id": "app-1", "role": "guest"},
	} {
		t.Run(name, func(t *testing.T) {
			claims["exp"] = time.Now().Add(time.Hour).Unix()
			tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
			tok.Header["kid"] = "v1"
			signed, err := tok.SignedString([]byte(testKeyOne))
			require.NoError(t, err)
			r := httptest.NewRequest(http.MethodGet, "/v1/agents/sessions", nil)
			r.Header.Set("Authorization", "Bearer "+signed)

			_, err = a.Authenticate(context.Background(), r)

			require.ErrorIs(t, err, ErrUnauthenticated)
		})
	}
}

// A guest or a user needs a user_id. An anonymous caller may go by a name, which stays apart
// from a verified user's by the kind.
func TestWhatEachKindMustNameAsItsUser(t *testing.T) {
	a, keyID, secret := keyedAuth(t, App{AppID: "app-1"})

	for _, row := range []struct {
		kind   Kind
		user   string
		refuse bool
	}{
		{KindGuest, "", true},
		{KindAuthenticated, "", true},
		{KindGuest, "g1", false},
		{KindAnonymous, "", false},
		{KindAnonymous, "device-1", false},
		{KindServer, "", false},
		{KindServer, "alice", false},
	} {
		t.Run(string(row.kind)+"/"+row.user, func(t *testing.T) {
			claims := jwt.MapClaims{"kind": string(row.kind)}
			if row.user != "" {
				claims["user_id"] = row.user
			}

			principal, err := a.Authenticate(context.Background(), signedRequest(t, keyID, secret, claims))

			if row.refuse {
				require.ErrorIs(t, err, ErrUnauthenticated)
				return
			}
			require.NoError(t, err)
			require.Equal(t, row.kind, principal.Kind)
			require.Equal(t, row.user, principal.UserID)
		})
	}
}

// An app whose secret is empty cannot sign a token anybody should believe: a token signed with an
// empty secret is refused rather than verified against it.
func TestAnAppWithAnEmptySecretAuthenticatesNobody(t *testing.T) {
	keyID, _ := mustCredential(t)
	a, err := New(Options{Mode: APIKey, Lookup: func(context.Context, string) (App, error) {
		return App{AppID: "app-1"}, nil
	}})
	require.NoError(t, err)
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"kind": "server", "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte(""))
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodGet, "/v1/agents/sessions?api_key="+keyID, nil)
	r.Header.Set("Authorization", "Bearer "+tok)

	_, err = a.Authenticate(context.Background(), r)

	require.ErrorIs(t, err, ErrUnauthenticated)
}

func TestProxyModeStartsOnlyWithSigningKeys(t *testing.T) {
	_, err := New(Options{Mode: Proxy})
	require.Error(t, err)
	require.ErrorContains(t, err, "ROUTER_AUTH_SIGNING_KEYS")

	_, err = New(Options{Mode: Proxy, SigningKeys: mustKeys(t, "v1:"+testKeyOne)})
	require.NoError(t, err)
}

// A management token issued in the future is refused: its lifetime would start later than it
// shows, and the 15 minutes a token may last would count from there.
func TestAManageTokenIssuedInTheFutureIsRefused(t *testing.T) {
	m := NewManage(mustKeys(t, "m1:"+testManage1))
	for _, ahead := range []time.Duration{time.Hour, 5 * time.Minute} {
		now := time.Now()
		tok, err := SignManageToken("m1", testManage1, ManageClaims{
			Scope: ScopeManage, ActorID: "staff:alice",
			IssuedAt: now.Add(ahead), ExpiresAt: now.Add(ahead + 5*time.Minute),
		})
		require.NoError(t, err)
		r := httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil)
		r.Header.Set("Authorization", "Bearer "+tok)

		_, err = m.AuthenticateManage(context.Background(), r, ScopeManage)

		require.ErrorIs(t, err, ErrUnauthenticated, ahead.String())
	}
}

func mustKeys(t *testing.T, raw string) KeySet {
	t.Helper()
	keys, err := ParseKeySet(raw)
	require.NoError(t, err)
	return keys
}
