package main

import (
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

type ConsentListenerSuite struct {
	suite.Suite
	addr string
	// router stands in for the router's whole handler: it answers every request with a teapot.
	router http.Handler
}

func TestConsentListenerSuite(t *testing.T) {
	suite.Run(t, new(ConsentListenerSuite))
}

func (s *ConsentListenerSuite) SetupTest() {
	free, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	s.addr = free.Addr().String()
	s.Require().NoError(free.Close())
	s.router = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
}

func (s *ConsentListenerSuite) get(path string) (int, error) {
	response, err := http.Get("http://" + s.addr + path)
	if err != nil {
		return 0, err
	}
	response.Body.Close()
	return response.StatusCode, nil
}

func (s *ConsentListenerSuite) awaitServing() {
	s.Require().Eventually(func() bool {
		_, err := s.get("/.well-known/oauth-client-metadata")
		return err == nil
	}, 5*time.Second, 10*time.Millisecond, "the consent listener never answered")
}

func (s *ConsentListenerSuite) TestItServesTheConsentRoutesThroughTheRouterAndNothingElse() {
	stop, _ := serveConsent(s.addr, s.router, false, time.Second, slog.New(slog.DiscardHandler))
	s.T().Cleanup(stop)
	s.awaitServing()

	code, err := s.get("/v1/agents/connectors/oauth/callback?state=s")
	s.Require().NoError(err)
	s.Equal(http.StatusTeapot, code, "a consent route reaches the router's handler")

	code, err = s.get("/v1/agents/configs")
	s.Require().NoError(err)
	s.Equal(http.StatusNotFound, code, "the rest of the API is not on this listener")
}

func (s *ConsentListenerSuite) TestAnEmptyAddressServesNothing() {
	stop, handOver := serveConsent("", s.router, true, time.Second, slog.New(slog.DiscardHandler))
	stop()
	handOver()
}

func (s *ConsentListenerSuite) TestItStopsBeingServedWhenStopped() {
	stop, _ := serveConsent(s.addr, s.router, false, time.Second, slog.New(slog.DiscardHandler))
	s.awaitServing()

	stop()
	stop()

	_, err := s.get("/.well-known/oauth-client-metadata")
	s.Error(err, "the listener still answers after the router stopped it")
}

func (s *ConsentListenerSuite) TestWithoutAnOverlapDeployADrainKeepsServing() {
	stop, handOver := serveConsent(s.addr, s.router, false, time.Second, slog.New(slog.DiscardHandler))
	s.T().Cleanup(stop)
	s.awaitServing()

	handOver()

	_, err := s.get("/.well-known/oauth-client-metadata")
	s.NoError(err, "nobody takes over the address, so the draining router keeps it")
}

func (s *ConsentListenerSuite) TestARouterTakingOverServesOnceTheOneBeforeHandsOver() {
	lines := &logged{}
	stopBefore, handOver := serveConsent(s.addr, s.router, true, time.Second, slog.New(slog.NewTextHandler(lines, nil)))
	s.awaitServing()
	stopAfter, _ := serveConsent(s.addr, s.router, true, time.Second, slog.New(slog.DiscardHandler))
	s.T().Cleanup(stopAfter)

	handOver()
	handOver()
	stopBefore()

	s.awaitServing()
	s.Equal(1, strings.Count(lines.String(), "stopped serving connector consents for the router taking over"))
}
