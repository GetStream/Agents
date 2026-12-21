package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/decisionmodel"
)

const answered = `{"model":"gpt-6-luna","answers":[{"type":"predicate","name":"heard","probability":0.95}],
	"usage":{"input_tokens":42,"output_tokens":0,"total_tokens":42}}`

type OpenAISuite struct {
	suite.Suite
	ctx    context.Context
	server *httptest.Server
	client *Client

	path    string
	auth    string
	body    map[string]any
	status  int
	respond string
}

func TestOpenAISuite(t *testing.T) {
	suite.Run(t, new(OpenAISuite))
}

func (s *OpenAISuite) SetupTest() {
	s.ctx = context.Background()
	s.status, s.respond = http.StatusOK, answered
	s.path, s.auth, s.body = "", "", nil
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.path, s.auth = r.URL.Path, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		s.body = map[string]any{}
		_ = json.Unmarshal(raw, &s.body)
		w.WriteHeader(s.status)
		_, _ = w.Write([]byte(s.respond))
	}))
	s.T().Cleanup(s.server.Close)

	client, err := New(Options{APIKey: "test-key", BaseURL: s.server.URL})
	s.Require().NoError(err)
	s.client = client
}

func (s *OpenAISuite) ask(state any, questions map[string]decisionmodel.Question) (decisionmodel.Result, error) {
	return s.client.Classify(s.ctx, decisionmodel.Request{State: state, Questions: questions})
}

func (s *OpenAISuite) heard() map[string]decisionmodel.Question {
	return map[string]decisionmodel.Question{"heard": decisionmodel.Noul("Did anyone speak?", "", "")}
}

func (s *OpenAISuite) questions() []map[string]any {
	raw, ok := s.body["questions"].([]any)
	s.Require().True(ok, "questions should be an array")
	out := make([]map[string]any, len(raw))
	for i, item := range raw {
		out[i] = item.(map[string]any)
	}
	return out
}

func (s *OpenAISuite) TestAKeyIsRequired() {
	s.T().Setenv(apiKeyEnvVar, "")

	_, err := New(Options{})

	s.ErrorContains(err, apiKeyEnvVar)
}

func (s *OpenAISuite) TestTheQuestionsGoToTheDecisionsAPIWithBearerAuth() {
	result, err := s.ask("hello?", s.heard())
	s.Require().NoError(err)

	s.Equal("/v1/decisions", s.path)
	s.Equal("Bearer test-key", s.auth)
	s.Equal(DefaultModel, s.body["model"])
	s.Equal("openai", s.client.Provider())
	s.Equal("gpt-6-luna", result.Model)
	s.InDelta(0.95, result.Answers["heard"].Yes, 0.001)
	s.EqualValues(42, result.Usage.InputTokens)
	s.Zero(result.Usage.OutputTokens)
}

func (s *OpenAISuite) TestABaseURLWithV1DoesNotDuplicateThePrefix() {
	client, err := New(Options{APIKey: "test-key", BaseURL: s.server.URL + "/v1"})
	s.Require().NoError(err)

	_, err = client.Classify(s.ctx, decisionmodel.Request{State: "hello?", Questions: s.heard()})
	s.Require().NoError(err)

	s.Equal("/v1/decisions", s.path)
}

func (s *OpenAISuite) TestAStateWithPartsGoesAsItsJSON() {
	_, err := s.ask(map[string]any{"policy": "SDK only", "message": "pizza?"}, s.heard())
	s.Require().NoError(err)

	s.JSONEq(`{"policy":"SDK only","message":"pizza?"}`, s.body["input"].(string))
}

func (s *OpenAISuite) TestANoulTranslatesToAPredicateWithItsCriteriaInInstructions() {
	_, err := s.ask("press one for billing", map[string]decisionmodel.Question{
		"heard": decisionmodel.Noul("Is this a recorded menu?", "A recording listing options.", "A person talking."),
	})
	s.Require().NoError(err)

	qs := s.questions()
	s.Require().Len(qs, 1)
	s.Equal("predicate", qs[0]["type"])
	s.Equal("heard", qs[0]["name"])
	s.Equal("Is this a recorded menu?\nTrue: A recording listing options.\nFalse: A person talking.", qs[0]["instructions"])
}

func (s *OpenAISuite) TestChoicesAndScoresTranslateBothWays() {
	s.respond = `{"model":"gpt-6-luna","answers":[
		{"type":"choice","name":"queue","choice":"billing","confidence":0.9,
			"probabilities":[{"value":"billing","probability":0.9},{"value":"other","probability":0.1}]},
		{"type":"score","name":"severity","score":1.4,"confidence":0.5,
			"probabilities":[
				{"value":0,"label":"low","probability":0.1},
				{"value":1,"label":"mid","probability":0.4},
				{"value":2,"label":"high","probability":0.5}
			]}],
		"usage":{"input_tokens":80,"output_tokens":0}}`

	result, err := s.ask("charged twice", map[string]decisionmodel.Question{
		"queue":    decisionmodel.Choice("Which queue?", map[string]string{"billing": "Payments.", "other": ""}),
		"severity": decisionmodel.Score("How severe?", []string{"low", "mid", "high"}),
	})
	s.Require().NoError(err)

	qs := s.questions()
	s.Require().Len(qs, 2)
	s.Equal("queue", qs[0]["name"])
	s.Equal("choice", qs[0]["type"])
	s.Equal([]any{
		map[string]any{"value": "billing", "description": "Payments."},
		map[string]any{"value": "other"},
	}, qs[0]["choices"])

	s.Equal("severity", qs[1]["name"])
	s.Equal("score", qs[1]["type"])
	s.Equal([]any{
		map[string]any{"label": "low"},
		map[string]any{"label": "mid"},
		map[string]any{"label": "high"},
	}, qs[1]["levels"])

	s.Equal("billing", result.Answers["queue"].Chosen)
	s.InDelta(0.9, result.Answers["queue"].Probabilities["billing"], 0.001)
	s.InDelta(0.9, result.Answers["queue"].Confidence, 0.001)
	s.InDelta(1.4, result.Answers["severity"].Level, 0.001)
	s.Equal("high", result.Answers["severity"].Legend["2"])
	s.InDelta(0.5, result.Answers["severity"].Probabilities["2"], 0.001)
}

func (s *OpenAISuite) TestARefusedQuestionIsAFailureRatherThanAZero() {
	s.respond = `{"model":"gpt-6-luna","answers":[{"type":"refusal","name":"heard"}],"usage":{"input_tokens":10}}`

	_, err := s.ask("hello?", s.heard())

	s.ErrorContains(err, "refused")
}

func (s *OpenAISuite) TestAnUnansweredQuestionIsAFailureRatherThanAZero() {
	_, err := s.ask("hello?", map[string]decisionmodel.Question{
		"heard":    decisionmodel.Noul("Did anyone speak?", "", ""),
		"shouting": decisionmodel.Noul("Is anyone shouting?", "", ""),
	})

	s.ErrorContains(err, "shouting")
}

func (s *OpenAISuite) TestAudioInputIsRefusedBeforeCallingTheAPI() {
	_, err := s.client.Classify(s.ctx, decisionmodel.Request{
		Audio:     []decisionmodel.Audio{{Data: []byte("wav"), MIMEType: "audio/wav"}},
		Questions: s.heard(),
	})

	s.ErrorContains(err, "audio input is not supported")
	s.Empty(s.path)
}

func (s *OpenAISuite) TestNothingIsSentForAnEmptyState() {
	_, err := s.ask("  ", s.heard())

	s.ErrorContains(err, "empty")
	s.Empty(s.path)
}

func (s *OpenAISuite) TestARequestWithNoQuestionsIsNotSent() {
	_, err := s.ask("hello?", map[string]decisionmodel.Question{})

	s.ErrorContains(err, "questions must have 1 item or more")
	s.Empty(s.path)
}

func (s *OpenAISuite) TestFailuresMapOntoTheContract() {
	cases := map[int]error{
		http.StatusTooManyRequests:     decisionmodel.ErrRateLimited,
		http.StatusInternalServerError: decisionmodel.ErrUnavailable,
		http.StatusBadGateway:          decisionmodel.ErrUnavailable,
		http.StatusServiceUnavailable:  decisionmodel.ErrUnavailable,
		http.StatusGatewayTimeout:      decisionmodel.ErrUnavailable,
	}
	for status, want := range cases {
		s.status, s.respond = status, `{"error":{"message":"try later"}}`
		_, err := s.ask("hello?", s.heard())
		s.ErrorIs(err, want, "status %d", status)
	}

	for _, status := range []int{http.StatusBadRequest, http.StatusPaymentRequired} {
		s.status, s.respond = status, `{"error":{"message":"no"}}`
		_, err := s.ask("hello?", s.heard())
		s.ErrorContains(err, "openai: the API returned")
		s.NotErrorIs(err, decisionmodel.ErrRateLimited)
		s.NotErrorIs(err, decisionmodel.ErrUnavailable)
	}
}

func (s *OpenAISuite) TestAnAPINobodyCanReachIsUnavailable() {
	client, err := New(Options{APIKey: "k", BaseURL: "http://127.0.0.1:1"})
	s.Require().NoError(err)

	_, err = client.Classify(s.ctx, decisionmodel.Request{State: "hello?", Questions: s.heard()})

	s.ErrorIs(err, decisionmodel.ErrUnavailable)
}
