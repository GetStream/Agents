package api

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/providers"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/oauth2code"
)

// A slack consent with no client tells the app to put its own Slack app with its signing
// secret, since that app's events reach the router only on the app's own route.
func TestASlackConsentWithoutAClientAsksForTheAppsSigningSecret(t *testing.T) {
	raw, err := fs.ReadFile(providers.FS, "slack.yaml")
	require.NoError(t, err)
	manifest, err := core.ParseManifest(raw)
	require.NoError(t, err)
	resolved, err := manifest.Resolve(oauth2code.Name, nil, nil)
	require.NoError(t, err)

	failure, ok := missingOAuthClient(oauth2code.ErrNoClient, resolved, "slack", "https://router.example/callback", false)

	require.True(t, ok)
	require.Equal(t, "the provider's consent could not be started: "+oauth2code.ErrNoClient.Error()+"; "+
		"put the app's own OAuth client with PUT /v1/agents/connectors/slack/oauth-client, giving its client_id and "+
		"client_secret, and the app's provider_app_id and signing_secret, which its events are verified with; "+
		"the client must list the redirect URI https://router.example/callback", failure.Message)
}
