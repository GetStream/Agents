// Package appliedcompute reaches open-weight models on Applied Compute's inference API.
//
// Applied Compute serves open-weight models and checkpoints its customers train on AC2,
// behind one OpenAI-compatible chat completions endpoint. A dedicated deployment is
// named <project>/<name> and a serverless model by its catalog slug, with no project
// prefix, so the model id in a routing entry is Applied Compute's name rather than the
// Hugging Face one. Serverless requests stay in the US when AC2_BASE_URL is
// https://us.inference.appliedcompute.com/v1.
package appliedcompute

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/openaicompat"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/openweights"
)

// ProviderName is the stable name used in routing config and stats.
const ProviderName = "appliedcompute"

// Host is where this provider's requests go and what pays for them.
var Host = openweights.Host{
	Provider:       ProviderName,
	APIKeyEnvVar:   "AC2_API_KEY",
	BaseURLEnvVar:  "AC2_BASE_URL",
	DefaultBaseURL: "https://inference.appliedcompute.com/v1",
}

// New builds the provider, reading the API key from the environment when it is not given.
func New(options openweights.Options) (*openaicompat.LLM, error) { return Host.New(options) }
