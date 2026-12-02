package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/suite"
)

type ConsentRoutesSuite struct {
	suite.Suite
}

func TestConsentRoutesSuite(t *testing.T) {
	suite.Run(t, new(ConsentRoutesSuite))
}

// serve sends method and path through ConsentRoutes and says what it answered and whether the
// router's handler saw it.
func (s *ConsentRoutesSuite) serve(method, path string) (int, bool) {
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusTeapot)
	})
	recorder := httptest.NewRecorder()
	ConsentRoutes(next).ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
	return recorder.Code, reached
}

func (s *ConsentRoutesSuite) TestTheConsentRoutesReachTheRouter() {
	for _, route := range [][2]string{
		{http.MethodGet, "/v1/agents/connectors/oauth/launch/auth-1"},
		{http.MethodPost, "/v1/agents/connectors/oauth/launch/auth-1"},
		{http.MethodGet, "/v1/agents/connectors/oauth/callback?state=s&code=c"},
		{http.MethodGet, "/.well-known/oauth-client-metadata"},
	} {
		code, reached := s.serve(route[0], route[1])
		s.True(reached, route)
		s.Equal(http.StatusTeapot, code, route)
	}
}

func (s *ConsentRoutesSuite) TestEveryOtherRouteIsNotServed() {
	for _, route := range [][2]string{
		{http.MethodGet, "/v1/agents/configs"},
		{http.MethodPost, "/v1/agents/sessions"},
		{http.MethodGet, "/v1/agents/connectors/oauth/launch/"},
		{http.MethodGet, "/v1/agents/connectors/oauth/launch/auth-1/more"},
		{http.MethodGet, "/v1/agents/connectors/github/oauth-client"},
		{http.MethodGet, "/healthz"},
		{http.MethodGet, "/"},
	} {
		code, reached := s.serve(route[0], route[1])
		s.False(reached, route)
		s.Equal(http.StatusNotFound, code, route)
	}
}

func (s *ConsentRoutesSuite) TestAnotherMethodOnAConsentRouteIsRefused() {
	code, reached := s.serve(http.MethodDelete, "/v1/agents/connectors/oauth/callback")
	s.False(reached)
	s.Equal(http.StatusMethodNotAllowed, code)
}

// Each route ConsentRoutes lets through is an operation the router specifies, by the same
// method and path, so a renamed consent route cannot leave this listener serving nothing.
func (s *ConsentRoutesSuite) TestThePatternsAreTheRoutersOwnOperations() {
	specified := map[string]bool{}
	for _, operation := range specifiedOperations((&Server{}).newAPI(chi.NewRouter()).OpenAPI()) {
		specified[operation.method+" "+operation.path] = true
	}
	for _, pattern := range ConsentPatterns() {
		s.True(specified[pattern], pattern)
	}
}
