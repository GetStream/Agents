package custom

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/pricing"
)

// mostBilled is what the provider says one response to params may bill, and the body it sent.
func (s *CustomSuite) mostBilled(contextWindow int64, params llm.ResponseParams) (pricing.Quantities, map[string]any) {
	provider, err := New(Options{Name: "mine", Model: "Qwen/Qwen3-8B", BaseURL: s.server.URL, ContextWindow: contextWindow})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = provider.Close() })
	body := s.askIn("Qwen/Qwen3-8B", contextWindow, params)
	return provider.MostBilled(params), body
}

func (s *CustomSuite) TestAnUncappedResponseMayBillTheDefaultCapItWasSent() {
	most, body := s.mostBilled(0, prompted(100))

	s.EqualValues(answerTokens, body["max_tokens"])
	s.Equal(pricing.Quantities{pricing.InputTokens: 101, pricing.OutputTokens: answerTokens}, most)
}

func (s *CustomSuite) TestACappedResponseMayBillItsOwnCap() {
	params := prompted(100)
	params.MaxOutputTokens = 300

	most, body := s.mostBilled(0, params)

	s.EqualValues(300, body["max_completion_tokens"])
	s.Equal(pricing.Quantities{pricing.InputTokens: 101, pricing.OutputTokens: 300}, most)
}

// The router reserves its own floor for a response sent with no cap.
func (s *CustomSuite) TestAResponseSentWithNoCapSaysNoOutput() {
	most, body := s.mostBilled(8192, prompted(7500))

	s.NotContains(body, "max_tokens")
	s.Equal(pricing.Quantities{pricing.InputTokens: 7501}, most)
}
