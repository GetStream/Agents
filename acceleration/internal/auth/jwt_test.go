package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/suite"
)

type JWTSuite struct {
	suite.Suite
	secret string
	auth   Authenticator
}

func TestJWTSuite(t *testing.T) {
	suite.Run(t, new(JWTSuite))
}

func (s *JWTSuite) SetupTest() {
	s.secret = "gateway-shared-secret"
	var err error
	s.auth, err = NewJWT(s.secret)
	s.Require().NoError(err)
}

func (s *JWTSuite) sign(secret string, claims JWTClaims) string {
	s.T().Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	s.Require().NoError(err)
	return token
}

func (s *JWTSuite) validClaims() JWTClaims {
	return JWTClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		},
		CustomerID: "org-1",
		AppID:      "app-1",
		UserID:     "user-1",
	}
}

func (s *JWTSuite) TestEmptySecretIsRefused() {
	_, err := NewJWT("   ")
	s.Require().Error(err)
}

func (s *JWTSuite) TestParseModeAcceptsJWT() {
	mode, err := ParseMode("jwt")
	s.Require().NoError(err)
	s.Equal(JWT, mode)
}

func (s *JWTSuite) TestValidBearerTokenAuthenticatesClient() {
	token := s.sign(s.secret, s.validClaims())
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
	claims.AuthType = AuthTypeServer
	claims.UserID = ""

	r := httptest.NewRequest(http.MethodPost, "/v1/sessions?api_key=pub-key", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.secret, claims))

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
	token := s.sign(s.secret, s.validClaims())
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
	token := s.sign(s.secret, s.validClaims())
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

func (s *JWTSuite) TestWrongSecretIsRefused() {
	token := s.sign("other-secret", s.validClaims())
	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+token)

	_, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestExpiredTokenIsRefused() {
	claims := s.validClaims()
	claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.secret, claims))

	_, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestTokenWithoutExpirationIsRefused() {
	claims := s.validClaims()
	claims.ExpiresAt = nil

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.secret, claims))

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

func (s *JWTSuite) TestMissingAppIDIsRefused() {
	claims := s.validClaims()
	claims.AppID = ""

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.secret, claims))

	_, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestMissingCustomerIDIsRefused() {
	claims := s.validClaims()
	claims.CustomerID = ""

	r := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	r.Header.Set("Authorization", "Bearer "+s.sign(s.secret, claims))

	_, err := s.auth.Authenticate(s.T().Context(), r)
	s.Require().ErrorIs(err, ErrUnauthenticated)
}

func (s *JWTSuite) TestRawHeadersCannotOverrideJWTClaims() {
	token := s.sign(s.secret, s.validClaims())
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
