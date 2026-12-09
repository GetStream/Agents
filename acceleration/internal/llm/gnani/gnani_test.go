package gnani

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
)

//go:embed testdata/answer.json
var answer string

type gnaniRequest struct {
	Model  string `json:"model"`
	Effort string `json:"reasoning_effort"`
}

type GnaniSuite struct {
	suite.Suite
	server *httptest.Server
	sent   chan gnaniRequest
}

func TestGnaniSuite(t *testing.T) {
	suite.Run(t, new(GnaniSuite))
}

func (s *GnaniSuite) SetupSuite() {
	s.sent = make(chan gnaniRequest, 1)
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer gnani-test-key" {
			http.Error(w, "wrong endpoint or key", http.StatusForbidden)
			return
		}
		var body gnaniRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.sent <- body
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: "+answer+"\ndata: [DONE]\n\n")
	}))
}

func (s *GnaniSuite) request(options Options, effort string) gnaniRequest {
	options.BaseURL = s.server.URL + "/v1"
	provider, err := New(options)
	s.Require().NoError(err)
	stream, err := provider.Create(s.T().Context(), llm.ResponseParams{
		Input: []llm.Message{{Role: llm.User, Content: "Hello."}}, Reasoning: llm.ReasoningParams{Effort: effort},
	})
	s.Require().NoError(err)
	_, err = llm.Collect(stream)
	s.Require().NoError(err)
	return <-s.sent
}

func (s *GnaniSuite) TestTheEnvironmentKeyOpensEvonWithThinkingOff() {
	s.T().Setenv(apiKeyEnvVar, "gnani-test-key")
	body := s.request(Options{}, "")
	s.Equal("evon-v3.5", body.Model)
	s.Equal("none", body.Effort)
}

func (s *GnaniSuite) TestARequestCanSwitchThinkingInEitherDirection() {
	options := Options{APIKey: "gnani-test-key"}
	s.Equal("high", s.request(options, "high").Effort)
	options.Thinking = true
	s.Equal("high", s.request(options, "").Effort)
	s.Equal("none", s.request(options, "none").Effort)
}

func (s *GnaniSuite) TestTheEnvironmentKeyIsRequiredWhenNoneIsSupplied() {
	s.T().Setenv(apiKeyEnvVar, "")
	_, err := New(Options{})
	s.ErrorContains(err, apiKeyEnvVar+" is required")
}

func (s *GnaniSuite) TestARequiredToolMustBeTheOnlyOneOffered() {
	provider, err := New(Options{APIKey: "gnani-test-key"})
	s.Require().NoError(err)
	params := llm.ResponseParams{ToolChoice: "required"}
	s.ErrorContains(provider.Capabilities().Validate(params), "exactly one tool")
	params.Tools = []llm.Tool{{Name: "weather"}}
	s.NoError(provider.Capabilities().Validate(params))
	params.Tools = append(params.Tools, llm.Tool{Name: "forecast"})
	s.ErrorContains(provider.Capabilities().Validate(params), "exactly one tool")
	params.ToolChoice = "auto"
	s.NoError(provider.Capabilities().Validate(params))
}
