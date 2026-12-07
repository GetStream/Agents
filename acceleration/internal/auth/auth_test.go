package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func mustCredential(t *testing.T) (keyID, secret string) {
	t.Helper()
	keyID, secret, err := NewCredential(Live)
	require.NoError(t, err)
	require.True(t, ValidKey(keyID))
	require.NotEmpty(t, secret)
	return keyID, secret
}

const (
	testKeyOne  = "test-signing-key-one-at-least-32-bytes"
	testKeyTwo  = "test-signing-key-two-at-least-32-bytes"
	testManage1 = "test-manage-key-one-at-least-32-bytes!"
	testManage2 = "test-manage-key-two-at-least-32-bytes!"
)

func TestParseKeySet(t *testing.T) {
	ks, err := ParseKeySet("")
	require.NoError(t, err)
	require.True(t, ks.Empty())

	ks, err = ParseKeySet("k1:" + testKeyOne + ", k2:" + testKeyTwo)
	require.NoError(t, err)
	require.Equal(t, 2, ks.Len())
	s1, ok := ks.Lookup("k1")
	require.True(t, ok)
	require.Equal(t, []byte(testKeyOne), s1)
	s2, ok := ks.Lookup("k2")
	require.True(t, ok)
	require.Equal(t, []byte(testKeyTwo), s2)
	_, ok = ks.Lookup("k3")
	require.False(t, ok)

	for _, bad := range []string{
		"no-colon",
		":empty-kid-with-a-32-byte-secret-here",
		"empty-secret:",
		"k1:too-short",
		"k1:" + testKeyOne + ",k1:" + testKeyTwo,
	} {
		_, err := ParseKeySet(bad)
		require.Error(t, err, bad)
	}
}

// A key set that is refused is logged when the router stops, so what it says must hold no secret:
// an entry is named by its place, and by its key id when it has one.
func TestAKeySetRefusalNamesTheEntryAndNeverQuotesIt(t *testing.T) {
	const secret = "PROBE-SECRET-0123456789abcdefghijklmnop"
	for _, row := range []struct {
		name string
		raw  string
		want string
	}{
		{"a bare secret with no kid", secret, "entry 1 of the key set has no key id"},
		{"an empty kid", ":" + secret, "entry 1 of the key set has no key id"},
		{"a secret holding a comma", "k1:" + testKeyOne + "," + secret, "entry 2 of the key set has no key id"},
		{"a secret that is too short", "k1:" + testKeyOne + ",k2:" + secret[:20], `entry 2 (key id "k2") of the key set must have a secret of at least 32 bytes`},
		{"a kid with no secret", "k1:", `entry 1 (key id "k1") of the key set has no secret`},
		{"a repeated kid", "k1:" + testKeyOne + ",k1:" + testKeyTwo, `entry 2 (key id "k1") of the key set repeats a key id`},
		{"an empty entry", "k1:" + testKeyOne + ",,k2:" + testKeyTwo, "entry 2 of the key set is empty"},
	} {
		t.Run(row.name, func(t *testing.T) {
			_, err := ParseKeySet(row.raw)

			require.ErrorContains(t, err, row.want)
			require.NotContains(t, err.Error(), secret)
			require.NotContains(t, err.Error(), testKeyOne)
			require.NotContains(t, err.Error(), testKeyTwo)
		})
	}
}

func TestNoAuthRequiresDevelopment(t *testing.T) {
	_, err := New(Options{Mode: NoAuth, Development: false})
	require.Error(t, err)
	require.ErrorContains(t, err, "DEVELOPMENT")

	a, err := New(Options{Mode: NoAuth, Development: true})
	require.NoError(t, err)

	tok, err := UnsignedToken(TokenClaims{
		Kind:           KindServer,
		OrganizationID: "org-1",
		AppID:          "app-1",
		UserID:         "u-1",
		Team:           "support",
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodGet, "/v1/agents/configs?api_key=vak_test_123", nil)
	req.Header.Set("Authorization", "Bearer "+tok)

	p, err := a.Authenticate(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, "org-1", p.OrganizationID)
	require.Equal(t, "app-1", p.AppID)
	require.Equal(t, KindServer, p.Kind)
	require.True(t, p.ServerSide)
	require.Equal(t, "u-1", p.UserID)
	require.Equal(t, "vak_test_123", p.APIKey)
	require.Equal(t, []string{"team:support"}, p.UsageCategories)

	// Signed JWT or alg="none" must be refused in noauth (alg must be unset).
	signed, err := SignTokenHS256("k1", "secret", TokenClaims{Kind: KindServer, AppID: "app-1"})
	require.NoError(t, err)
	reqSigned := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	reqSigned.Header.Set("Authorization", "Bearer "+signed)
	_, err = a.Authenticate(context.Background(), reqSigned)
	require.ErrorIs(t, err, ErrUnauthenticated)

	noneTok := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"kind": "server", "app_id": "app-1"})
	rawNone, err := noneTok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	require.NoError(t, err)
	reqNone := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	reqNone.Header.Set("Authorization", "Bearer "+rawNone)
	_, err = a.Authenticate(context.Background(), reqNone)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Unsigned header with a non-empty signature part (h.p.sig) must be refused in noauth.
	reqWithSig := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	reqWithSig.Header.Set("Authorization", "Bearer "+tok+"trailing-sig")
	_, err = a.Authenticate(context.Background(), reqWithSig)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Missing Bearer prefix is refused.
	require.Empty(t, ExtractBearerToken(httptest.NewRequest(http.MethodGet, "/", nil)))
	badPrefixReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	badPrefixReq.Header.Set("Authorization", "Token "+tok)
	require.Empty(t, ExtractBearerToken(badPrefixReq))

	// Missing app_id is unauthenticated.
	noApp, err := UnsignedToken(TokenClaims{Kind: KindServer})
	require.NoError(t, err)
	reqNoApp := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	reqNoApp.Header.Set("Authorization", "Bearer "+noApp)
	_, err = a.Authenticate(context.Background(), reqNoApp)
	require.ErrorIs(t, err, ErrUnauthenticated)
}

func TestAPIKeyModeHS256(t *testing.T) {
	keyID, secret := mustCredential(t)
	_, otherSecret := mustCredential(t)

	lookup := func(_ context.Context, key string) (App, error) {
		if key != keyID {
			return App{}, ErrUnauthenticated
		}
		return App{
			AppID:          "app-42",
			OrganizationID: "org-7",
			Secret:         secret,
			Levels:         Levels{NoAnonymous: true, NoGuest: false},
		}, nil
	}
	a, err := New(Options{Mode: APIKey, Lookup: lookup})
	require.NoError(t, err)

	// Server JWT over HTTP.
	serverTok, err := SignTokenHS256("", secret, TokenClaims{
		Kind:      KindServer,
		UserID:    "acted-user",
		ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodGet, "/v1/agents/configs?api_key="+keyID, nil)
	req.Header.Set("Authorization", "Bearer "+serverTok)

	p, err := a.Authenticate(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, "app-42", p.AppID)
	require.Equal(t, "org-7", p.OrganizationID)
	require.Equal(t, KindServer, p.Kind)
	require.True(t, p.ServerSide)
	require.Equal(t, "acted-user", p.UserID)
	require.Equal(t, keyID, p.APIKey)

	// WebSocket upgrade uses Sec-WebSocket-Protocol: stream-agents.v1, stream-auth.<jwt>.
	userTok, err := SignTokenHS256("", secret, TokenClaims{
		Kind:      KindAuthenticated,
		UserID:    "alice",
		ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	wsReq := httptest.NewRequest(http.MethodGet, "/v1/agents/socket?api_key="+keyID, nil)
	wsReq.Header.Set("Upgrade", "websocket")
	wsReq.Header.Set("Connection", "Upgrade")
	wsReq.Header.Set("Sec-WebSocket-Protocol", WSProtocol+", "+WSAuthProtocolPrefix+userTok)

	p, err = a.Authenticate(context.Background(), wsReq)
	require.NoError(t, err)
	require.Equal(t, KindAuthenticated, p.Kind)
	require.False(t, p.ServerSide)
	require.Equal(t, "alice", p.UserID)

	// Wrong secret is rejected.
	badTok, err := SignTokenHS256("", otherSecret, TokenClaims{
		Kind:      KindServer,
		ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	badReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs?api_key="+keyID, nil)
	badReq.Header.Set("Authorization", "Bearer "+badTok)
	_, err = a.Authenticate(context.Background(), badReq)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Expired token is rejected.
	expTok, err := SignTokenHS256("", secret, TokenClaims{
		Kind:      KindServer,
		ExpiresAt: time.Now().Add(-time.Minute),
	})
	require.NoError(t, err)
	expReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs?api_key="+keyID, nil)
	expReq.Header.Set("Authorization", "Bearer "+expTok)
	_, err = a.Authenticate(context.Background(), expReq)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Missing exp is rejected in api_key mode.
	noExp := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"kind": "server"})
	rawNoExp, err := noExp.SignedString([]byte(secret))
	require.NoError(t, err)
	noExpReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs?api_key="+keyID, nil)
	noExpReq.Header.Set("Authorization", "Bearer "+rawNoExp)
	_, err = a.Authenticate(context.Background(), noExpReq)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Refused user level returns ErrLevelRefused with AppID populated.
	anonTok, err := SignTokenHS256("", secret, TokenClaims{
		Kind:      KindAnonymous,
		ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	anonReq := httptest.NewRequest(http.MethodGet, "/v1/agents/sessions?api_key="+keyID, nil)
	anonReq.Header.Set("Authorization", "Bearer "+anonTok)
	p, err = a.Authenticate(context.Background(), anonReq)
	require.ErrorIs(t, err, ErrLevelRefused)
	require.Equal(t, "app-42", p.AppID)

	// AuthenticateAnonymous checks app level policy too: refused when RefuseAnonymous is set.
	anonAuth, ok := a.(AnonymousAuthenticator)
	require.True(t, ok)
	guestReq := httptest.NewRequest(http.MethodPost, "/v1/agents/guests?api_key="+keyID, nil)
	p, err = anonAuth.AuthenticateAnonymous(context.Background(), guestReq)
	require.ErrorIs(t, err, ErrLevelRefused)
	require.Equal(t, "app-42", p.AppID)

	// And succeeds when anonymous is allowed.
	openAuth, err := New(Options{
		Mode: APIKey,
		Lookup: func(_ context.Context, key string) (App, error) {
			if key != keyID {
				return App{}, ErrUnauthenticated
			}
			return App{OrganizationID: "org-1", AppID: "app-42", Secret: secret}, nil
		},
	})
	require.NoError(t, err)
	p, err = openAuth.(AnonymousAuthenticator).AuthenticateAnonymous(context.Background(), guestReq)
	require.NoError(t, err)
	require.Equal(t, "app-42", p.AppID)
	require.Equal(t, KindAnonymous, p.Kind)
	require.False(t, p.ServerSide)

	// Kind validation: authenticated requires user_id; anonymous may go by a name.
	badAuthTok, err := SignTokenHS256("", secret, TokenClaims{Kind: KindAuthenticated, ExpiresAt: time.Now().Add(time.Hour)})
	require.NoError(t, err)
	badAuthReq := httptest.NewRequest(http.MethodGet, "/v1/agents/sessions?api_key="+keyID, nil)
	badAuthReq.Header.Set("Authorization", "Bearer "+badAuthTok)
	_, err = a.Authenticate(context.Background(), badAuthReq)
	require.ErrorIs(t, err, ErrUnauthenticated)

	anonWithUser, err := SignTokenHS256("", secret, TokenClaims{
		Kind:      KindAnonymous,
		UserID:    "device-1",
		ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	anonWithUserReq := httptest.NewRequest(http.MethodGet, "/v1/agents/sessions?api_key="+keyID, nil)
	anonWithUserReq.Header.Set("Authorization", "Bearer "+anonWithUser)
	p, err = openAuth.Authenticate(context.Background(), anonWithUserReq)
	require.NoError(t, err)
	require.Equal(t, KindAnonymous, p.Kind)
	require.Equal(t, "device-1", p.UserID)

	// HS384 algorithm is rejected in api_key mode (strict HS256).
	hs384Tok, err := jwt.NewWithClaims(jwt.SigningMethodHS384, jwt.MapClaims{
		"kind": "server",
		"exp":  time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte(secret))
	require.NoError(t, err)
	hs384Req := httptest.NewRequest(http.MethodGet, "/v1/agents/configs?api_key="+keyID, nil)
	hs384Req.Header.Set("Authorization", "Bearer "+hs384Tok)
	_, err = a.Authenticate(context.Background(), hs384Req)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Claimed app_id and organization_id in JWT are ignored in api_key mode (DB lookup wins).
	spoofTok, err := SignTokenHS256("", secret, TokenClaims{
		Kind:           KindServer,
		AppID:          "victim-app",
		OrganizationID: "victim-org",
		ExpiresAt:      time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	spoofReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs?api_key="+keyID, nil)
	spoofReq.Header.Set("Authorization", "Bearer "+spoofTok)
	p, err = a.Authenticate(context.Background(), spoofReq)
	require.NoError(t, err)
	require.Equal(t, "app-42", p.AppID)
	require.Equal(t, "org-7", p.OrganizationID)

	// WebSocket upgrade in api_key mode rejects Authorization-only (requires Sec-WebSocket-Protocol).
	wsAuthOnly := httptest.NewRequest(http.MethodGet, "/v1/agents/socket?api_key="+keyID, nil)
	wsAuthOnly.Header.Set("Upgrade", "websocket")
	wsAuthOnly.Header.Set("Connection", "Upgrade")
	wsAuthOnly.Header.Set("Authorization", "Bearer "+userTok)
	_, err = a.Authenticate(context.Background(), wsAuthOnly)
	require.ErrorIs(t, err, ErrUnauthenticated)
}

func TestProxyModeHS256(t *testing.T) {
	keys, err := ParseKeySet("v1:" + testKeyOne + ",v2:" + testKeyTwo)
	require.NoError(t, err)

	a, err := New(Options{Mode: Proxy, SigningKeys: keys})
	require.NoError(t, err)

	// Signed with v2 kid over HTTP.
	tok, err := SignTokenHS256("v2", testKeyTwo, TokenClaims{
		Kind:            KindAuthenticated,
		OrganizationID:  "org-9",
		AppID:           "app-9",
		APIKey:          "public-key-1",
		UserID:          "bob",
		UsageCategories: []string{"team:alpha", "feature:voice"},
		ExpiresAt:       time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodGet, "/v1/agents/sessions?api_key=spoofed-query-key", nil)
	req.Header.Set("Authorization", "Bearer "+tok)

	p, err := a.Authenticate(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, "org-9", p.OrganizationID)
	require.Equal(t, "app-9", p.AppID)
	require.Equal(t, "bob", p.UserID)
	require.Equal(t, KindAuthenticated, p.Kind)
	require.False(t, p.ServerSide)
	require.Equal(t, "public-key-1", p.APIKey)
	require.Equal(t, []string{"feature:voice", "team:alpha"}, p.UsageCategories)

	// Unsigned ?api_key= query param is ignored when the proxy JWT omits the api_key claim.
	noKeyClaimTok, err := SignTokenHS256("v2", testKeyTwo, TokenClaims{
		Kind:      KindServer,
		AppID:     "app-9",
		ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	noKeyClaimReq := httptest.NewRequest(http.MethodGet, "/v1/agents/sessions?api_key=spoofed-query-key", nil)
	noKeyClaimReq.Header.Set("Authorization", "Bearer "+noKeyClaimTok)
	p, err = a.Authenticate(context.Background(), noKeyClaimReq)
	require.NoError(t, err)
	require.Empty(t, p.APIKey)

	// WebSocket upgrade in proxy mode ALSO uses Authorization: Bearer (gateway injects header).
	wsReq := httptest.NewRequest(http.MethodGet, "/v1/agents/socket?api_key=public-key-1", nil)
	wsReq.Header.Set("Upgrade", "websocket")
	wsReq.Header.Set("Connection", "Upgrade")
	wsReq.Header.Set("Authorization", "Bearer "+tok)
	p, err = a.Authenticate(context.Background(), wsReq)
	require.NoError(t, err)
	require.Equal(t, "app-9", p.AppID)

	// Token without kid tries all keys in KeySet.
	noKidTok, err := SignTokenHS256("", testKeyOne, TokenClaims{
		Kind:      KindServer,
		AppID:     "app-9",
		ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	noKidReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	noKidReq.Header.Set("Authorization", "Bearer "+noKidTok)
	p, err = a.Authenticate(context.Background(), noKidReq)
	require.NoError(t, err)
	require.True(t, p.ServerSide)

	// Unknown kid is refused even if signed with an empty key or another key.
	unknownKidJWT := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"kind":   "server",
		"app_id": "app-9",
		"exp":    time.Now().Add(time.Hour).Unix(),
	})
	unknownKidJWT.Header["kid"] = "unknown-kid"
	unknownKidTok, err := unknownKidJWT.SignedString([]byte(""))
	require.NoError(t, err)
	unknownKidReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	unknownKidReq.Header.Set("Authorization", "Bearer "+unknownKidTok)
	_, err = a.Authenticate(context.Background(), unknownKidReq)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// HS384 is refused in proxy mode.
	hs384Proxy := jwt.NewWithClaims(jwt.SigningMethodHS384, jwt.MapClaims{
		"kind":   "server",
		"app_id": "app-9",
		"exp":    time.Now().Add(time.Hour).Unix(),
	})
	hs384Proxy.Header["kid"] = "v1"
	rawHS384Proxy, err := hs384Proxy.SignedString([]byte(testKeyOne))
	require.NoError(t, err)
	hs384ProxyReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	hs384ProxyReq.Header.Set("Authorization", "Bearer "+rawHS384Proxy)
	_, err = a.Authenticate(context.Background(), hs384ProxyReq)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Missing exp is refused in proxy mode.
	noExpProxy := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"kind":   "server",
		"app_id": "app-9",
	})
	noExpProxy.Header["kid"] = "v1"
	rawNoExpProxy, err := noExpProxy.SignedString([]byte(testKeyOne))
	require.NoError(t, err)
	noExpProxyReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	noExpProxyReq.Header.Set("Authorization", "Bearer "+rawNoExpProxy)
	_, err = a.Authenticate(context.Background(), noExpProxyReq)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Unknown secret is refused.
	badTok, err := SignTokenHS256("v1", "wrong-secret-of-sufficient-length-here", TokenClaims{
		Kind:      KindServer,
		AppID:     "app-9",
		ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	badReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	badReq.Header.Set("Authorization", "Bearer "+badTok)
	_, err = a.Authenticate(context.Background(), badReq)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Invalid usage category returns ErrInvalidUsageCategories with tenant populated.
	badCatTok, err := SignTokenHS256("v1", testKeyOne, TokenClaims{
		Kind:            KindServer,
		OrganizationID:  "org-9",
		AppID:           "app-9",
		UsageCategories: []string{"bad category with spaces"},
		ExpiresAt:       time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	badCatReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs", nil)
	badCatReq.Header.Set("Authorization", "Bearer "+badCatTok)
	p, err = a.Authenticate(context.Background(), badCatReq)
	require.ErrorIs(t, err, ErrInvalidUsageCategories)
	require.Equal(t, "app-9", p.AppID)
}

func TestManageAuth(t *testing.T) {
	// Empty KeySet disables Management API.
	disabled := NewManage(KeySet{})
	req := httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil)
	_, err := disabled.AuthenticateManage(context.Background(), req, ScopeManage)
	require.ErrorIs(t, err, ErrManageDisabled)

	keys, err := ParseKeySet("m1:" + testManage1 + ",m2:" + testManage2)
	require.NoError(t, err)
	m := NewManage(keys)

	now := time.Now()
	tok, err := SignManageToken("m2", testManage2, ManageClaims{
		Scope:     ScopeManage,
		ActorID:   "staff:alice",
		ActorName: "Alice",
		IssuedAt:  now,
		ExpiresAt: now.Add(5 * time.Minute),
	})
	require.NoError(t, err)
	req = httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil)
	req.Header.Set("Authorization", "Bearer "+tok)

	p, err := m.AuthenticateManage(context.Background(), req, ScopeManage)
	require.NoError(t, err)
	require.Equal(t, "m2", p.KeyID)
	require.Equal(t, ScopeManage, p.Scope)
	require.Equal(t, "staff:alice", p.ActorID)
	require.Equal(t, "Alice", p.ActorName)

	// activity:read token works on activity endpoint, forbidden on admin endpoint.
	actTok, err := SignManageToken("m1", testManage1, ManageClaims{
		Scope:     ScopeActivityRead,
		ActorID:   "cron:activity",
		IssuedAt:  now,
		ExpiresAt: now.Add(5 * time.Minute),
	})
	require.NoError(t, err)
	actReq := httptest.NewRequest(http.MethodGet, "/v1/manage/activity", nil)
	actReq.Header.Set("Authorization", "Bearer "+actTok)

	p, err = m.AuthenticateManage(context.Background(), actReq, ScopeManage, ScopeActivityRead)
	require.NoError(t, err)
	require.Equal(t, ScopeActivityRead, p.Scope)

	_, err = m.AuthenticateManage(context.Background(), actReq, ScopeManage)
	require.ErrorIs(t, err, ErrForbidden)

	// Missing actor_id is rejected.
	noActor, err := SignManageToken("m1", testManage1, ManageClaims{
		Scope:     ScopeManage,
		IssuedAt:  now,
		ExpiresAt: now.Add(5 * time.Minute),
	})
	require.NoError(t, err)
	noActorReq := httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil)
	noActorReq.Header.Set("Authorization", "Bearer "+noActor)
	_, err = m.AuthenticateManage(context.Background(), noActorReq, ScopeManage)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Excessive TTL (> MaxManageTokenTTL + skew) is rejected.
	longLived, err := SignManageToken("m1", testManage1, ManageClaims{
		Scope:     ScopeManage,
		ActorID:   "staff:alice",
		IssuedAt:  now,
		ExpiresAt: now.Add(MaxManageTokenTTL + 2*time.Minute),
	})
	require.NoError(t, err)
	longReq := httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil)
	longReq.Header.Set("Authorization", "Bearer "+longLived)
	_, err = m.AuthenticateManage(context.Background(), longReq, ScopeManage)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Unknown scope is rejected.
	badScope, err := SignManageToken("m1", testManage1, ManageClaims{
		Scope:     "superadmin",
		ActorID:   "staff:alice",
		IssuedAt:  now,
		ExpiresAt: now.Add(5 * time.Minute),
	})
	require.NoError(t, err)
	badScopeReq := httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil)
	badScopeReq.Header.Set("Authorization", "Bearer "+badScope)
	_, err = m.AuthenticateManage(context.Background(), badScopeReq, ScopeManage)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// HS384 is rejected on ManageAuth.
	hs384Manage := jwt.NewWithClaims(jwt.SigningMethodHS384, jwt.MapClaims{
		"scope":    ScopeManage,
		"actor_id": "staff:alice",
		"iat":      now.Unix(),
		"exp":      now.Add(time.Minute).Unix(),
	})
	hs384Manage.Header["kid"] = "m1"
	rawHS384Manage, err := hs384Manage.SignedString([]byte(testManage1))
	require.NoError(t, err)
	hs384ManageReq := httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil)
	hs384ManageReq.Header.Set("Authorization", "Bearer "+rawHS384Manage)
	_, err = m.AuthenticateManage(context.Background(), hs384ManageReq, ScopeManage)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Missing exp is rejected on ManageAuth.
	noExpManage := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"scope":    ScopeManage,
		"actor_id": "staff:alice",
		"iat":      now.Unix(),
	})
	noExpManage.Header["kid"] = "m1"
	rawNoExpManage, err := noExpManage.SignedString([]byte(testManage1))
	require.NoError(t, err)
	noExpManageReq := httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil)
	noExpManageReq.Header.Set("Authorization", "Bearer "+rawNoExpManage)
	_, err = m.AuthenticateManage(context.Background(), noExpManageReq, ScopeManage)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Missing kid is rejected.
	noKid, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"scope":    ScopeManage,
		"actor_id": "staff:alice",
		"iat":      now.Unix(),
		"exp":      now.Add(time.Minute).Unix(),
	}).SignedString([]byte(testManage1))
	require.NoError(t, err)
	noKidReq := httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil)
	noKidReq.Header.Set("Authorization", "Bearer "+noKid)
	_, err = m.AuthenticateManage(context.Background(), noKidReq, ScopeManage)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Missing iat is rejected.
	noIat := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"scope":    ScopeManage,
		"actor_id": "staff:alice",
		"exp":      now.Add(time.Minute).Unix(),
	})
	noIat.Header["kid"] = "m1"
	rawNoIat, err := noIat.SignedString([]byte(testManage1))
	require.NoError(t, err)
	noIatReq := httptest.NewRequest(http.MethodGet, "/v1/manage/status", nil)
	noIatReq.Header.Set("Authorization", "Bearer "+rawNoIat)
	_, err = m.AuthenticateManage(context.Background(), noIatReq, ScopeManage)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Lookup error propagates cleanly in api_key mode.
	sentinel := errors.New("db down")
	failing, err := New(Options{Mode: APIKey, Lookup: func(context.Context, string) (App, error) { return App{}, sentinel }})
	require.NoError(t, err)
	keyID, secret := mustCredential(t)
	sTok, err := SignTokenHS256("", secret, TokenClaims{Kind: KindServer, ExpiresAt: time.Now().Add(time.Hour)})
	require.NoError(t, err)
	fReq := httptest.NewRequest(http.MethodGet, "/v1/agents/configs?api_key="+keyID, nil)
	fReq.Header.Set("Authorization", "Bearer "+sTok)
	_, err = failing.Authenticate(context.Background(), fReq)
	require.ErrorIs(t, err, sentinel)
	require.True(t, strings.Contains(err.Error(), "db down"))
}

func TestKindHelpers(t *testing.T) {
	require.True(t, KindServer.IsServer())
	require.False(t, KindAuthenticated.IsServer())

	require.True(t, KindGuest.IsGuest())
	require.False(t, KindAuthenticated.IsGuest())

	require.True(t, KindAnonymous.IsAnonymous())
	require.False(t, KindGuest.IsAnonymous())

	require.True(t, KindAuthenticated.IsEndUser())
	require.True(t, KindGuest.IsEndUser())
	require.False(t, KindServer.IsEndUser())
	require.False(t, KindAnonymous.IsEndUser())
	require.False(t, Kind("").IsEndUser())

	kind, ok := KindGuest.UserRecordKind()
	require.True(t, ok)
	require.Equal(t, "guest", kind)

	kind, ok = KindAuthenticated.UserRecordKind()
	require.True(t, ok)
	require.Equal(t, "authenticated", kind)

	kind, ok = KindServer.UserRecordKind()
	require.True(t, ok)
	require.Equal(t, "authenticated", kind)

	_, ok = KindAnonymous.UserRecordKind()
	require.False(t, ok)
	_, ok = Kind("").UserRecordKind()
	require.False(t, ok)
}
