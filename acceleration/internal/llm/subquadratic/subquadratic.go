// Package subquadratic reaches the vendor's models through an OpenAI-compatible chat
// completions endpoint.
package subquadratic

import (
	"errors"
	"log/slog"
	"os"

	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/openaicompat"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// ProviderName is the stable name used in routing config and stats.
const ProviderName = "subquadratic"

// apiKeyEnvVar holds the credentials when Options does not.
const apiKeyEnvVar = "SUBQUADRATIC_API_KEY"

// baseURLEnvVar overrides the endpoint for a deployment that reaches the vendor elsewhere.
const baseURLEnvVar = "SUBQUADRATIC_BASE_URL"

// TODO(verify): the vendor's API base URL was not in the announcement facts; this is the
// conventional host until the vendor's docs settle it.
const defaultBaseURL = "https://api.subquadratic.ai/v1"

// DefaultModel is the API id of the model this integration adds.
const DefaultModel = "subq-savant-1.5"

// defaultModel is used when the caller names no model.
const defaultModel = DefaultModel

// Options configures the provider.
type Options struct {
	APIKey  string
	Model   string
	BaseURL string
	Logger  *slog.Logger
}

// New builds the provider, reading the API key from the environment when it is not given.
func New(options Options) (*openaicompat.LLM, error) {
	if options.APIKey == "" {
		options.APIKey = keypool.Getenv(apiKeyEnvVar)
	}
	if options.APIKey == "" {
		return nil, stack.Wrap(errors.New("subquadratic: " + apiKeyEnvVar + " is required"))
	}
	if options.Model == "" {
		options.Model = defaultModel
	}
	if options.BaseURL == "" {
		options.BaseURL = os.Getenv(baseURLEnvVar)
	}
	if options.BaseURL == "" {
		options.BaseURL = defaultBaseURL
	}

	// TODO(verify): the vendor's docs were not available here, so reasoning efforts, input
	// modalities, tool choices, prompt caching and structured output are left undeclared
	// and only the chat-completions defaults are claimed.
	return openaicompat.New(openaicompat.Options{
		Provider:     ProviderName,
		Model:        options.Model,
		APIKey:       options.APIKey,
		KeyVar:       apiKeyEnvVar,
		BaseURL:      options.BaseURL,
		Capabilities: llm.Capabilities{},
		Logger:       options.Logger,
	})
}
