//go:build integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/errcode"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// ResponsesListSuite tests the turns that GET /v1/agents/sessions/{id}/responses returns.
type ResponsesListSuite struct {
	RouterSuite
}

func TestResponsesListSuite(t *testing.T) {
	runSuite(t, new(ResponsesListSuite))
}

func (s *ResponsesListSuite) SetupTest() {
	s.useFixture("standard")
}

// listed returns each turn of the session from the list, by id.
func (s *ResponsesListSuite) listed(sessionID string) map[string]map[string]any {
	var page struct {
		Items []map[string]any `json:"items"`
	}
	status, body := s.serverClient.call(http.MethodGet, "/v1/agents/sessions/"+sessionID+"/responses", nil)
	s.Require().Equal(http.StatusOK, status, string(body))
	s.Require().NoError(json.Unmarshal(body, &page))
	byID := map[string]map[string]any{}
	for _, item := range page.Items {
		byID[item["id"].(string)] = item
	}
	return byID
}

// finished records a turn of the session that ended with failure and its code.
func (s *ResponsesListSuite) finished(sessionID, failure, code string) string {
	ctx := context.Background()
	s.Require().Eventually(func() bool {
		_, err := s.store.Sessions.Get(ctx, s.customerID(), sessionID)
		return err == nil
	}, settleFor, 20*time.Millisecond, "the session's row was never written")
	id := s.utils.uuid()
	s.Require().NoError(s.store.Responses.Insert(ctx, &store.AgentResponse{
		ID: id, SessionID: sessionID, CustomerID: s.customerID(), Said: "Hello", CreatedAt: time.Now().UTC(),
	}))
	s.Require().NoError(s.store.Responses.Finish(ctx, s.customerID(), id, store.ResponseFailed, failure, code, time.Now().UTC()))
	return id
}

// Defect: the list returned a failed turn with only its error. A client then had only the text
// to identify the failure.
func (s *ResponsesListSuite) TestAFailedResponseSaysItsErrorCode() {
	opened := s.serverClient.createSession(CreateSessionRequest{})
	failed := s.finished(opened.Id, "llm failed", errcode.ModelFailed)

	turn := s.listed(opened.Id)[failed]

	s.Equal("llm failed", turn["error"])
	s.Equal(errcode.ModelFailed, turn["error_code"])
}

// Defect: the list returned an empty error_code for a turn that the router wrote before it stored
// codes. A client can read the empty value as a code.
func (s *ResponsesListSuite) TestAResponseRecordedBeforeCodesHasNoErrorCode() {
	opened := s.serverClient.createSession(CreateSessionRequest{})
	earlier := s.finished(opened.Id, "llm failed", "")

	turn := s.listed(opened.Id)[earlier]

	s.Equal("llm failed", turn["error"])
	s.NotContains(turn, "error_code")
}
