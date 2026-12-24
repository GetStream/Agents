package main

import (
	"log/slog"
	"net"
	"net/http"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
)

// SigningKeysStartupSuite starts the router with ROUTER_AUTH_SIGNING_KEYS as its serve command
// does, with no database, Redis or Stream app.
type SigningKeysStartupSuite struct {
	suite.Suite
	settings config.Config
	stopped  chan error
}

func TestSigningKeysStartupSuite(t *testing.T) {
	suite.Run(t, new(SigningKeysStartupSuite))
}

func (s *SigningKeysStartupSuite) SetupTest() {
	s.settings = config.Defaults()
	s.settings.Development = true
	s.settings.Auth.Mode = string(auth.Proxy)
	s.settings.Limits.Mode = config.LimitsOff
	opened, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	s.settings.Addr = opened.Addr().String()
	s.Require().NoError(opened.Close())
}

// start runs the router as its serve command does. A router still running when the test ends is
// stopped with SIGTERM, which run handles only while it runs.
func (s *SigningKeysStartupSuite) start() {
	s.stopped = make(chan error, 1)
	go func() { s.stopped <- run(s.settings, slog.New(slog.DiscardHandler)) }()
}

func (s *SigningKeysStartupSuite) stop() {
	s.NoError(syscall.Kill(os.Getpid(), syscall.SIGTERM))
	select {
	case err := <-s.stopped:
		s.NoError(err)
	case <-time.After(30 * time.Second):
		s.Fail("the router did not stop on SIGTERM")
	}
}

// A key set that does not read stops the router at start, in every auth mode, rather than leaving
// it to refuse every hook the gateway sends.
func (s *SigningKeysStartupSuite) TestASigningKeySetThatDoesNotReadStopsTheRouter() {
	s.settings.Auth.Mode = string(auth.NoAuth)
	s.settings.Auth.SigningKeys = "not-a-key-set"

	s.start()

	select {
	case err := <-s.stopped:
		s.ErrorContains(err, "auth.signing_keys")
	case <-time.After(10 * time.Second):
		s.Fail("the router started with a signing key set that does not read")
		s.stop()
	}
}

// The router hands its signing keys on to the API server, which refuses to start in proxy mode
// without them.
func (s *SigningKeysStartupSuite) TestAProxyRouterWithSigningKeysStarts() {
	s.settings.Auth.SigningKeys = "v1:test-signing-key-at-least-32-bytes"

	s.start()

	client := http.Client{Timeout: time.Second, Transport: &http.Transport{}}
	s.T().Cleanup(client.CloseIdleConnections)
	deadline := time.Now().Add(30 * time.Second)
	for {
		select {
		case err := <-s.stopped:
			s.Require().NoError(err, "the router stopped instead of serving")
			s.FailNow("the router stopped without an error")
		default:
		}
		response, err := client.Get("http://" + s.settings.Addr + "/health")
		if err == nil {
			s.Require().NoError(response.Body.Close())
			s.Equal(http.StatusOK, response.StatusCode)
			s.stop()
			return
		}
		s.Require().True(time.Now().Before(deadline), "the router never answered: %v", err)
		time.Sleep(50 * time.Millisecond)
	}
}
