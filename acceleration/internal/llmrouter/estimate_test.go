package llmrouter

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/anthropic"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/llmtest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/pricing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

// pictures is a request of three pictures and no text, capped at 100 output tokens.
func pictures() llm.ResponseParams {
	return llm.ResponseParams{Input: []llm.Message{llmtest.Pictures()}, MaxOutputTokens: 100}
}

func claudeSession(t *testing.T) *Session {
	provider, err := Started(anthropic.New(anthropic.Options{APIKey: "test", Model: "claude-opus-5"}))
	require.NoError(t, err)
	return newSession(provider, routing.ProviderConfig{Provider: "anthropic", Model: "claude-opus-5"}, routing.Owner{}, nil, nil)
}

func TestAnUnfundedOrganizationReservesEachPictureAtTheMostClaudeBillsForOne(t *testing.T) {
	estimate := claudeSession(t).estimate(pictures(), true)

	require.Equal(t, pricing.Quantities{pricing.OutputTokens: 100, pricing.CacheWriteInputTokens: 3 * 4_784}, estimate)
}

func TestAFundedOrganizationEstimatesPicturesAsBefore(t *testing.T) {
	estimate := claudeSession(t).estimate(pictures(), false)

	require.Equal(t, pricing.Quantities{pricing.InputTokens: 765 + 85 + 765, pricing.OutputTokens: 100}, estimate)
}

func TestAProviderThatCannotSayTheMostItBillsEstimatesPicturesAsBefore(t *testing.T) {
	session := newSession(newStubLLM(), routing.ProviderConfig{Provider: "stub", Model: "stub-model"}, routing.Owner{}, nil, nil)

	require.Equal(t, pricing.Quantities{pricing.InputTokens: 765 + 85 + 765, pricing.OutputTokens: 100}, session.estimate(pictures(), true))
}
