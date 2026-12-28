package api

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

type SessionCreateDelegatesSuite struct {
	suite.Suite
}

func TestSessionCreateDelegatesSuite(t *testing.T) {
	suite.Run(t, new(SessionCreateDelegatesSuite))
}

// A fork or a started voice answers a missing setting in fixed words, so a delegate that logs nothing would leave
// nobody able to tell which setting it is.
func (s *SessionCreateDelegatesSuite) TestAMissingSettingIsLoggedThroughTheDelegate() {
	var logged strings.Builder
	server := &Server{logger: slog.New(slog.NewTextHandler(&logged, nil))}

	server.logNotConfigured(reqctx.WithRequestID(s.T().Context(), "request-1"), "app-1", session.ErrNotConfigured)

	s.Contains(logged.String(), `level=WARN msg="a session lacks a setting of this deployment" app_id=app-1 request_id=request-1`)
}
