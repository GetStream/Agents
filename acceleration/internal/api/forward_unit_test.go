package api

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// A list is about no session, so it is not looked up where one lives: from a region away from
// the shared database that lookup is a round trip on every page.
func TestTheSessionListIsAboutNoSession(t *testing.T) {
	_, ok := sessionInPath("/v1/agents/sessions/query")
	require.False(t, ok)

	id, ok := sessionInPath("/v1/agents/sessions/s-1/responses")
	require.True(t, ok)
	require.Equal(t, "s-1", id)
}

func TestTheReviewAnalysisIsAboutNoCall(t *testing.T) {
	_, ok := callInPath("/v1/agents/calls/reviews/analysis")
	require.False(t, ok)

	id, ok := callInPath("/v1/agents/calls/c-1/transcript")
	require.True(t, ok)
	require.Equal(t, "c-1", id)
}

// A dial to Redis still waiting when the bound passes fails as Go's connect reports it, with the poller's deadline
// rather than the context's. That is the directory not answering in time all the same.
func TestADialThatRunsOutOfTimeIsASlowDirectory(t *testing.T) {
	dial := &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}

	_, err := inDirectoryTime(t.Context(), func(context.Context) (string, error) { return "", dial })

	require.ErrorIs(t, err, errDirectorySlow)
}

// A read that fails for another reason is passed on as it is, so a caller can tell it from a slow directory.
func TestADirectoryReadThatFailsIsNotASlowDirectory(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", errors.New("connection refused"))}

	_, err := inDirectoryTime(t.Context(), func(context.Context) (string, error) { return "", refused })

	require.ErrorIs(t, err, refused)
	require.NotErrorIs(t, err, errDirectorySlow)
}
