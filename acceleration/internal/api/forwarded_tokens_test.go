//go:build integration

package api

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

// ForwardedTokensSuite verifies gateway-vouched webhook routing in proxy mode.
type ForwardedTokensSuite struct {
	suite.Suite
	ctx      context.Context
	store    *store.Store
	sealer   *auth.Sealer
	app      int64
	customer string
}

func TestForwardedTokensSuite(t *testing.T) {
	runSuite(t, new(ForwardedTokensSuite))
}

func (s *ForwardedTokensSuite) SetupSuite() {
	dsn := os.Getenv("ROUTER_POSTGRES_DSN")
	if dsn == "" {
		s.T().Skip("ROUTER_POSTGRES_DSN must be set")
	}
	s.ctx = context.Background()
	opened, err := store.Open(testDatabase(s.T(), dsn))
	s.Require().NoError(err)
	s.Require().NoError(opened.Migrate(s.ctx))
	s.store = opened
	s.T().Cleanup(func() { s.Require().NoError(opened.Close()) })
	s.sealer, err = auth.NewSealer("forwarded tokens suite")
	s.Require().NoError(err)
}

func (s *ForwardedTokensSuite) SetupTest() {
	s.app = 1_000_000_000 + rand.Int64N(8_000_000_000)
	s.customer = streamapp.CustomerOf(s.app)
}

func (s *ForwardedTokensSuite) router(mode auth.Mode) *httptest.Server {
	forwarded, err := streamapp.NewForwarded(streamapp.ForwardedOptions{
		Store: s.store, Sealer: s.sealer, BaseURL: "https://chat.stream-io-api.com",
		Logger: slog.New(slog.DiscardHandler),
	})
	s.Require().NoError(err)
	stored, err := streamapp.NewStored(streamapp.StoredOptions{
		Store: s.store, Forwarded: forwarded, Logger: slog.New(slog.DiscardHandler),
		Deployment: streamapp.NewDeployment(streamapp.DeploymentOptions{APIKey: "deploy-key", Secret: "deploy-secret", App: 1, Strict: true}),
	})
	s.Require().NoError(err)
	keys, err := auth.ParseKeySet(suiteProxyKeyID + ":" + suiteProxySigningKey)
	s.Require().NoError(err)
	opts := auth.Options{Mode: mode}
	if mode == auth.Proxy {
		opts.SigningKeys = keys
	} else {
		opts.Development = true
	}
	authenticator, err := auth.New(opts)
	s.Require().NoError(err)
	server, err := NewServer(Options{
		Permissions: testPermissions,
		Routers:     map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		Auth:        authenticator,
		AuthMode:    mode,
		Stream:      streamapp.NewClients(stored, streamapp.ClientsOptions{}),
		Logger:      slog.New(slog.DiscardHandler),
	})
	s.Require().NoError(err)
	running := httptest.NewServer(server.Handler())
	s.T().Cleanup(running.Close)
	return running
}

func (s *ForwardedTokensSuite) send(router *httptest.Server, method, path, body string, headers map[string]string) int {
	request, err := http.NewRequest(method, router.URL+path, strings.NewReader(body))
	s.Require().NoError(err)
	request.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := router.Client().Do(request)
	s.Require().NoError(err)
	s.Require().NoError(response.Body.Close())
	return response.StatusCode
}

func (s *ForwardedTokensSuite) hook() string {
	return `{"type":"message.new","channel_type":"agent","channel_id":"room-1","message":{"id":"m-1","text":"hi","user":{"id":"u-1"}}}`
}

func (s *ForwardedTokensSuite) TestAHookTheGatewayVouchedForIsTakenWithoutTheAppsSecret() {
	headers := map[string]string{auth.HookAppHeader: s.customer}

	status := s.send(s.router(auth.Proxy), http.MethodPost, "/v1/chat/hooks/stream/"+s.customer, s.hook(), headers)

	s.Equal(http.StatusOK, status)
}

func (s *ForwardedTokensSuite) TestAHookNobodyVouchedForIsRefused() {
	status := s.send(s.router(auth.Proxy), http.MethodPost, "/v1/chat/hooks/stream/"+s.customer, s.hook(),
		map[string]string{signatureHeader: "not-a-signature"})

	s.Equal(http.StatusUnauthorized, status)
}

func (s *ForwardedTokensSuite) TestAHookVouchedForAnotherAppIsRefused() {
	headers := map[string]string{auth.HookAppHeader: strconv.FormatInt(s.app+1, 10)}

	status := s.send(s.router(auth.Proxy), http.MethodPost, "/v1/chat/hooks/stream/"+s.customer, s.hook(), headers)

	s.Equal(http.StatusUnauthorized, status)
}

func (s *ForwardedTokensSuite) TestAVouchIsNotBelievedOutsideProxyMode() {
	headers := map[string]string{auth.HookAppHeader: s.customer}

	status := s.send(s.router(auth.NoAuth), http.MethodPost, "/v1/chat/hooks/stream/"+s.customer, s.hook(), headers)

	s.Equal(http.StatusUnauthorized, status)
}
