package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
)

type ReplicateSourceSuite struct {
	suite.Suite
}

func TestReplicateSourceSuite(t *testing.T) {
	suite.Run(t, new(ReplicateSourceSuite))
}

const (
	sourceKey    = "the-source-key"
	sourceSecret = "the-source-secret"
	exportBody   = `{"table":"agents","row":{}}`
)

func (s *ReplicateSourceSuite) serve(check func(r *http.Request) (int, string)) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body := check(r)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	s.T().Cleanup(server.Close)
	return server.URL
}

func (s *ReplicateSourceSuite) source(sourceURL, key, secret string, flags ...string) *deployment {
	options, err := parseReplicate(append([]string{
		"--from", sourceURL + "/", "--api-key", key, "--api-secret", secret,
	}, flags...))
	s.Require().NoError(err)
	return options.source
}

func (s *ReplicateSourceSuite) read(source *deployment, path string, query map[string]string) (string, error) {
	body, err := source.get(context.Background(), path, query)
	if err != nil {
		return "", err
	}
	defer body.Close()
	read, err := io.ReadAll(body)
	return string(read), err
}

func (s *ReplicateSourceSuite) gateway() string {
	return s.serve(func(r *http.Request) (int, string) {
		if r.URL.Query().Get("api_key") != sourceKey {
			return http.StatusUnauthorized, `{"code":2,"message":"api_key not found"}`
		}
		raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		claims := jwt.MapClaims{}
		_, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) {
			return []byte(sourceSecret), nil
		}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Name}))
		if err != nil {
			return http.StatusUnauthorized, `{"code":5,"message":"token is invalid"}`
		}
		if claims["kind"] != string(auth.KindServer) {
			return http.StatusForbidden, `{"code":17,"message":"not a server-side token"}`
		}
		return http.StatusOK, r.URL.RawQuery
	})
}

func (s *ReplicateSourceSuite) direct() (string, string, string) {
	keyID, secret, err := auth.NewCredential(auth.Live)
	s.Require().NoError(err)
	authenticator, err := auth.New(auth.Options{
		Mode: auth.APIKey,
		Lookup: func(_ context.Context, key string) (auth.App, error) {
			if key != keyID {
				return auth.App{}, auth.ErrUnauthenticated
			}
			return auth.App{
				AppID:  "the-source-app",
				Secret: secret,
			}, nil
		},
	})
	s.Require().NoError(err)
	url := s.serve(func(r *http.Request) (int, string) {
		principal, err := authenticator.Authenticate(r.Context(), r)
		if err != nil || !principal.ServerSide {
			return http.StatusUnauthorized, `{"error":{"message":"unauthenticated"}}`
		}
		return http.StatusOK, exportBody
	})
	return url, keyID, secret
}

func (s *ReplicateSourceSuite) TestASourceBehindTheStreamGatewayIsExported() {
	query, err := s.read(s.source(s.gateway(), sourceKey, sourceSecret), "/v1/data/export", nil)

	s.Require().NoError(err)
	s.Require().Equal(url.Values{"api_key": {sourceKey}}.Encode(), query)
}

func (s *ReplicateSourceSuite) TestASourceBehindTheStreamGatewayIsAskedForChangesSinceTheCursor() {
	query, err := s.read(s.source(s.gateway(), sourceKey, sourceSecret), "/v1/data/changes", map[string]string{"after": "42"})

	s.Require().NoError(err)
	s.Require().Equal(url.Values{"api_key": {sourceKey}, "after": {"42"}}.Encode(), query)
}

func (s *ReplicateSourceSuite) TestASourceReachedDirectlyWithHS256KeyIsCopied() {
	directURL, keyID, secret := s.direct()
	body, err := s.read(s.source(directURL, keyID, secret), "/v1/data/export", nil)

	s.Require().NoError(err)
	s.Require().Equal(exportBody, body)
}

func (s *ReplicateSourceSuite) TestWrongKeyIsRefused() {
	directURL, keyID, _ := s.direct()
	_, err := s.read(s.source(directURL, keyID, sourceSecret), "/v1/data/export", nil)

	s.Require().ErrorContains(err, "401 Unauthorized")
}

func (s *ReplicateSourceSuite) TestFullIsAskedForOnlyWhenTheFlagIsGiven() {
	args := []string{"--from", "http://source", "--api-key", sourceKey, "--api-secret", sourceSecret}

	asked, err := parseReplicate(append(args, "--full"))
	s.Require().NoError(err)
	plain, err := parseReplicate(args)
	s.Require().NoError(err)

	s.True(asked.full)
	s.False(plain.full)
}

func (s *ReplicateSourceSuite) TestTheCaughtUpMessageTellsTheNextRunToPassAs() {
	s.Contains(caughtUpMessage(7, "acme"), "once more, with --as acme,")
	s.Contains(caughtUpMessage(7, "other"), "once more, with --as other,")
}

func (s *ReplicateSourceSuite) TestTheCutOverNeedsNoSource() {
	options, err := parseReplicate([]string{"--resume", "--as", "acme"})

	s.Require().NoError(err)
	s.Require().True(options.resume)
	s.Require().Equal("acme", options.as)
	s.Require().Nil(options.source)
}

func (s *ReplicateSourceSuite) TestTheCutOverNeedsTheAppTheRowsLandedUnder() {
	_, err := parseReplicate([]string{"--resume"})

	s.Require().ErrorContains(err, "--resume --as <app id>")
}

func (s *ReplicateSourceSuite) TestTheCutOverRefusesToCatchUpFromTheSourceFirst() {
	_, err := parseReplicate([]string{"--resume", "--as", "acme", "--from", "http://source", "--api-key", sourceKey, "--api-secret", sourceSecret})

	s.Require().ErrorContains(err, "--resume --as <app id>")
}
