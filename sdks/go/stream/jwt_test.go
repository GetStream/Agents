package stream

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/suite"
)

type Ed25519AuthSuite struct {
	suite.Suite
	publicKey     ed25519.PublicKey
	privateKeyPEM string
}

func TestEd25519AuthSuite(t *testing.T) {
	suite.Run(t, new(Ed25519AuthSuite))
}

func (s *Ed25519AuthSuite) SetupTest() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)

	der, err := x509.MarshalPKCS8PrivateKey(priv)
	s.Require().NoError(err)

	s.publicKey = pub
	s.privateKeyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func (s *Ed25519AuthSuite) parseBearer(header http.Header) jwt.MapClaims {
	s.T().Helper()
	raw, ok := strings.CutPrefix(header.Get("Authorization"), "Bearer ")
	s.Require().True(ok, "expected Authorization: Bearer <token>, got %q", header.Get("Authorization"))

	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(raw, claims,
		func(*jwt.Token) (any, error) { return s.publicKey, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithExpirationRequired(),
	)
	s.Require().NoError(err)
	return claims
}

func (s *Ed25519AuthSuite) TestInvalidPrivateKeyIsRefusedAtResolve() {
	_, err := Backend{URL: "http://localhost:8080", PrivateKey: "not-a-key"}.Resolve()
	s.Require().Error(err)
}

func (s *Ed25519AuthSuite) TestServerCredentialsSignEdDSAWithBearerHeader() {
	resolved, err := Backend{
		URL:             "http://localhost:8080",
		APIKey:          "pub-key",
		CustomerID:      "org-1",
		AppID:           "app-1",
		PrivateKey:      s.privateKeyPEM,
		Team:            "sales",
		UsageCategories: []string{"support"},
	}.Resolve()
	s.Require().NoError(err)

	headers, err := resolved.Credentials()
	s.Require().NoError(err)
	s.Empty(headers.Get(APIKeyHeader))
	s.Empty(headers.Get(AuthTypeHeader))

	claims := s.parseBearer(headers)
	s.Equal("org-1", claims["customer_id"])
	s.Equal("app-1", claims["app_id"])
	s.Equal("server", claims["kind"])
	s.Equal("sales", claims["team"])
	s.Equal([]any{"support"}, claims["usage_categories"])
	s.NotContains(claims, "user_id")
}

func (s *Ed25519AuthSuite) TestClientCredentialsSetClientAuthTypeAndUserID() {
	resolved, err := Backend{
		URL:        "http://localhost:8080",
		APIKey:     "pub-key",
		CustomerID: "org-1",
		AppID:      "app-1",
		UserID:     "user-42",
		PrivateKey: s.privateKeyPEM,
	}.Resolve()
	s.Require().NoError(err)

	headers, err := resolved.Credentials()
	s.Require().NoError(err)

	claims := s.parseBearer(headers)
	s.Equal("authenticated", claims["kind"])
	s.Equal("user-42", claims["user_id"])
}

func (s *Ed25519AuthSuite) TestClientSendsBearerHeaderAndAPIKeyQueryParam() {
	var gotHeader http.Header
	var gotQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Clone()
		gotQuery = r.URL.Query()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	api, err := Backend{
		URL:        server.URL,
		APIKey:     "pub-key",
		CustomerID: "org-1",
		AppID:      "app-1",
		PrivateKey: s.privateKeyPEM,
	}.Client()
	s.Require().NoError(err)

	_, err = api.GetAppSettingsWithResponse(s.T().Context())
	s.Require().NoError(err)
	s.Equal("pub-key", gotQuery.Get("api_key"))

	claims := s.parseBearer(gotHeader)
	s.Equal("server", claims["kind"])
	s.Equal("app-1", claims["app_id"])
}

func (s *Ed25519AuthSuite) TestSocketAddressAttachesAPIKeyPreservingQuery() {
	backend := Backend{
		URL:        "https://router.example.com",
		APIKey:     "pub-key",
		PrivateKey: s.privateKeyPEM,
	}

	got := backend.socketAddress("/v1/dispatch", url.Values{"capacity": {"4"}})
	parsed, err := url.Parse(got)
	s.Require().NoError(err)
	s.Equal("wss", parsed.Scheme)
	s.Equal("/v1/dispatch", parsed.Path)
	s.Equal("4", parsed.Query().Get("capacity"))
	s.Equal("pub-key", parsed.Query().Get("api_key"))
}
