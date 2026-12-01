package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/suite"
)

type JWTSuite struct {
	suite.Suite
	publicKey    ed25519.PublicKey
	privateKey   ed25519.PrivateKey
	publicKeyPEM string
	auth         Authenticator
}

func TestJWTSuite(t *testing.T) {
	suite.Run(t, new(JWTSuite))
}

func (s *JWTSuite) SetupTest() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)

	der, err := x509.MarshalPKIXPublicKey(pub)
	s.Require().NoError(err)

	s.publicKey = pub
	s.privateKey = priv
	s.publicKeyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))

	s.auth, err = NewJWT(s.publicKeyPEM)
	s.Require().NoError(err)
}

func (s *JWTSuite) sign(key ed25519.PrivateKey, claims JWTClaims) string {
	s.T().Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(key)
	s.Require().NoError(err)
	return token
}

func (s *JWTSuite) validClaims() JWTClaims {
	return JWTClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		},
		Kind:       string(KindAuthenticated),
		CustomerID: "org-1",
		AppID:      "app-1",
		UserID:     "user-1",
	}
}

func (s *JWTSuite) TestEmptyPublicKeyIsRefused() {
	_, err := NewJWT("   ")
	s.Require().Error(err)
}

func (s *JWTSuite) TestInvalidPublicKeyIsRefused() {
	_, err := NewJWT("not-a-pem-key")
	s.Require().Error(err)
}

func (s *JWTSuite) TestNilLookupIsRefused() {
	_, err := NewJWTWithLookup(nil)
	s.Require().Error(err)
}

func (s *JWTSuite) TestParseModeAcceptsJWT() {
	mode, err := ParseMode("jwt")
	s.Require().NoError(err)
	s.Equal(JWT, mode)
}

func (s *JWTSuite) TestValidBearerTokenAuthenticatesClient() {
	token := s.sign(s.privateKey, s.validClaims())
	r := httptest.NewRequest(http.MethodGet, "/v1/sessions?api_key=pub-key", nil)
	r.Header.Set("Authorization", "Bearer "+token)

	principal, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().NoError(err)
	s.Equal(Principal{
		OrganizationID: "org-1",
		AppID:          "app-1",
		UserID:         "user-1",
		Kind:           KindAuthenticated,
		ServerSide:     false,
		APIKey:         "pub-key",
	}, principal)
}

func (s *JWTSuite) TestValidBearerTokenAuthenticatesServer() {
	claims := s.validClaims()
	claims.Kind = string(KindServer)
	claims.UserID = ""

	r := httptest.NewRequest(http.MethodPost, "/v1/sessions?api_key=pub-key", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, claims))

	principal, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().NoError(err)
	s.Equal(Principal{
		OrganizationID: "org-1",
		AppID:          "app-1",
		Kind:           KindServer,
		ServerSide:     true,
		APIKey:         "pub-key",
	}, principal)
}

func (s *JWTSuite) TestWebSocketProtocolCarriesBareToken() {
	token := s.sign(s.privateKey, s.validClaims())
	r := httptest.NewRequest(http.MethodGet, "/v1/sessions/1/events?api_key=pub-key", nil)
	r.Header.Set("Sec-WebSocket-Protocol", token)

	principal, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().NoError(err)
	s.Equal("org-1", principal.OrganizationID)
	s.Equal("app-1", principal.AppID)
	s.Equal("user-1", principal.UserID)
	s.Equal("pub-key", principal.APIKey)
}

func (s *JWTSuite) TestWebSocketProtocolCarriesTokenAlongsideSubprotocol() {
	token := s.sign(s.privateKey, s.validClaims())
	r := httptest.NewRequest(http.MethodGet, "/v1/sessions/1/events?api_key=pub-key", nil)
	r.Header.Set("Sec-WebSocket-Protocol", "bearer, "+token)

	principal, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().NoError(err)
	s.Equal("app-1", principal.AppID)
	s.Equal("user-1", principal.UserID)
}

func (s *JWTSuite) TestMissingTokenIsRefused() {
	r := httptest.NewRequest(http.MethodGet, "/v1/sessions?api_key=pub-key", nil)

	_, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestWrongKeyIsRefused() {
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)

	token := s.sign(otherPriv, s.validClaims())
	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+token)

	_, err = s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestExpiredTokenIsRefused() {
	claims := s.validClaims()
	claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, claims))

	_, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestTokenWithoutExpirationIsRefused() {
	claims := s.validClaims()
	claims.ExpiresAt = nil

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, claims))

	_, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestUnsignedNoneAlgorithmIsRefused() {
	token, err := jwt.NewWithClaims(jwt.SigningMethodNone, s.validClaims()).SignedString(jwt.UnsafeAllowNoneSignatureType)
	s.Require().NoError(err)

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+token)

	_, err = s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestSymmetricHS256TokenIsRefused() {
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, s.validClaims()).SignedString([]byte(s.publicKeyPEM))
	s.Require().NoError(err)

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+token)

	_, err = s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestMissingAppIDIsRefused() {
	claims := s.validClaims()
	claims.AppID = ""

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, claims))

	_, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestMissingCustomerIDIsRefused() {
	claims := s.validClaims()
	claims.CustomerID = ""

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, claims))

	_, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestRawHeadersCannotOverrideJWTClaims() {
	token := s.sign(s.privateKey, s.validClaims())
	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set(AuthTypeHeader, AuthTypeServer)
	r.Header.Set(AppHeader, "victim-app")
	r.Header.Set(OrganizationHeader, "victim-org")
	r.Header.Set(UserHeader, "victim-user")

	principal, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().NoError(err)
	s.Equal("org-1", principal.OrganizationID)
	s.Equal("app-1", principal.AppID)
	s.Equal("user-1", principal.UserID)
	s.False(principal.ServerSide)
	s.Equal(KindAuthenticated, principal.Kind)
}

func (s *JWTSuite) TestLookupResolvesTenantFromPublicKeyAndIgnoresClaimTenant() {
	authenticator, err := NewJWTWithLookup(func(_ context.Context, apiKey string) (PublicKeyApp, error) {
		if apiKey != "pub-key" {
			return PublicKeyApp{}, ErrUnauthenticated
		}
		return PublicKeyApp{
			OrganizationID: "resolved-org",
			AppID:          "resolved-app",
			PublicKey:      s.publicKey,
		}, nil
	})
	s.Require().NoError(err)

	claims := s.validClaims()
	claims.CustomerID = "spoofed-org"
	claims.AppID = "spoofed-app"

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions?api_key=pub-key", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, claims))

	principal, err := authenticator.Authenticate(s.T().Context(), r)
	s.Require().NoError(err)
	s.Equal("resolved-org", principal.OrganizationID)
	s.Equal("resolved-app", principal.AppID)
	s.Equal("user-1", principal.UserID)
	s.Equal("pub-key", principal.APIKey)
}

func (s *JWTSuite) TestLookupWithoutAPIKeyIsRefused() {
	authenticator, err := NewJWTWithLookup(func(_ context.Context, _ string) (PublicKeyApp, error) {
		return PublicKeyApp{OrganizationID: "org-1", AppID: "app-1", PublicKey: s.publicKey}, nil
	})
	s.Require().NoError(err)

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, s.validClaims()))

	_, err = authenticator.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestNoVerifyParsesClaimsWithoutCheckingSignature() {
	authenticator := NewJWTNoVerify()

	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)

	claims := s.validClaims()
	claims.ExpiresAt = nil

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(otherPriv, claims))

	principal, err := authenticator.Authenticate(s.T().Context(), r)
	s.Require().NoError(err)
	s.Equal("org-1", principal.OrganizationID)
	s.Equal("app-1", principal.AppID)
	s.Equal("user-1", principal.UserID)
	s.Equal(KindAuthenticated, principal.Kind)
}

func (s *JWTSuite) TestKeyRotationAcceptsCurrentAndPreviousPublicKey() {
	prevPub, prevPriv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	prevDER, err := x509.MarshalPKIXPublicKey(prevPub)
	s.Require().NoError(err)
	prevPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: prevDER}))

	authenticator, err := NewJWT(s.publicKeyPEM, prevPEM)
	s.Require().NoError(err)

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(prevPriv, s.validClaims()))

	principal, err := authenticator.Authenticate(s.T().Context(), r)
	s.Require().NoError(err)
	s.Equal("app-1", principal.AppID)
}

func (s *JWTSuite) TestUsageCategoriesAndTeamAreReadFromClaims() {
	claims := s.validClaims()
	claims.UsageCategories = []string{"support", "voice"}
	claims.Team = "sales"

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, claims))

	principal, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().NoError(err)
	s.Equal([]string{"support", "team:sales", "voice"}, principal.UsageCategories)
}

func (s *JWTSuite) TestReservedTeamPrefixInUsageCategoriesIsRefused() {
	claims := s.validClaims()
	claims.UsageCategories = []string{"team:sales"}

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, claims))

	_, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrInvalidUsageCategories)
}

func (s *JWTSuite) TestGuestAndAnonymousKindsMapAndEnforceUserID() {
	guestClaims := s.validClaims()
	guestClaims.Kind = string(KindGuest)
	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, guestClaims))

	principal, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().NoError(err)
	s.Equal(KindGuest, principal.Kind)
	s.Equal("user-1", principal.UserID)
	s.False(principal.ServerSide)

	anonClaims := s.validClaims()
	anonClaims.Kind = string(KindAnonymous)
	r2 := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r2.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, anonClaims))

	principal, err = s.auth.Authenticate(s.T().Context(), r2)
	s.Require().NoError(err)
	s.Equal(KindAnonymous, principal.Kind)
	s.Empty(principal.UserID)
	s.False(principal.ServerSide)

	invalidKind := s.validClaims()
	invalidKind.Kind = "unknown"
	r3 := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r3.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, invalidKind))
	_, err = s.auth.Authenticate(s.T().Context(), r3)
	s.Require().ErrorIs(err, ErrUnauthenticated)

	missingUser := s.validClaims()
	missingUser.UserID = ""
	r4 := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r4.Header.Set("Authorization", "Bearer "+s.sign(s.privateKey, missingUser))
	_, err = s.auth.Authenticate(s.T().Context(), r4)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}
