// Package gnani serves Evon through Gnani's OpenAI-compatible Chat Completions API.
package gnani

import (
	"cmp"
	"errors"
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/openaicompat"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

const (
	ProviderName = "gnani"
	apiKeyEnvVar = "GNANI_API_KEY"
	defaultModel = "evon-v3.5"
	baseURL      = "https://api.vachana.ai/v1"
)

// Options configures the model instance.
type Options struct {
	APIKey, Model, BaseURL string
	Thinking               bool
	Logger                 *slog.Logger
}

// New builds an Evon provider. Thinking is off for live conversations unless requested.
func New(options Options) (*openaicompat.LLM, error) {
	key := options.APIKey
	if key == "" {
		key = keypool.Getenv(apiKeyEnvVar)
	}
	if key == "" {
		return nil, stack.Wrap(errors.New("gnani: " + apiKeyEnvVar + " is required"))
	}
	model := llm.Capabilities{
		// Evon has a switch. Lower efforts would still spend as much as high.
		ReasoningEfforts:        []string{"none", "high"},
		ThinksOnlyWhenAsked:     !options.Thinking,
		StreamsReasoning:        options.Thinking,
		RequiredToolMustBeAlone: true,
		JSONSchema:              true,
	}
	if options.Thinking {
		model.DefaultEffort = "high"
	}
	return openaicompat.New(openaicompat.Options{
		Provider: ProviderName, Model: cmp.Or(options.Model, defaultModel),
		APIKey: key, KeyVar: apiKeyEnvVar, BaseURL: cmp.Or(options.BaseURL, baseURL),
		Capabilities: model,
		RequestFields: func(_ llm.ResponseParams, effort string) map[string]any {
			// Omitting reasoning_effort enables thinking on Gnani's API.
			return map[string]any{"reasoning_effort": cmp.Or(effort, "none")}
		},
		Logger: options.Logger,
	})
}
