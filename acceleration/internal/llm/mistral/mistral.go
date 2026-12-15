// Package mistral serves Mistral AI models over Mistral's native EU OpenAI-compatible API.
package mistral

import (
	"errors"
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/openaicompat"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// ProviderName is the stable name used in routing config and stats.
const ProviderName = "mistral"

// apiKeyEnvVar holds the credentials when Options does not.
const apiKeyEnvVar = "MISTRAL_API_KEY"

const defaultBaseURL = "https://api.mistral.ai/v1"

const defaultModel = "mistral-large-latest"

// Options configures the provider.
type Options struct {
	APIKey, Model, BaseURL string
	Logger                 *slog.Logger
}

// New builds the provider, reading the API key from the environment when it is not given.
func New(options Options) (*openaicompat.LLM, error) {
	if options.APIKey == "" {
		options.APIKey = keypool.Getenv(apiKeyEnvVar)
	}
	if options.APIKey == "" {
		return nil, stack.Wrap(errors.New("mistral: " + apiKeyEnvVar + " is required"))
	}
	if options.Model == "" {
		options.Model = defaultModel
	}
	if options.BaseURL == "" {
		options.BaseURL = defaultBaseURL
	}

	return openaicompat.New(openaicompat.Options{
		Provider:          ProviderName,
		Model:             options.Model,
		APIKey:            options.APIKey,
		KeyVar:            apiKeyEnvVar,
		BaseURL:           options.BaseURL,
		StrictRoles:       true,
		SystemTurnsAsUser: true,
		Capabilities: llm.Capabilities{
			InputModalities: []string{llm.ModalityImage},
			JSONSchema:      true,
		},
		Logger: options.Logger,
	})
}
