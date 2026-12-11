package api

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/providers"
)

// slack_bot's operator client goes only to the app with its record, so its users sign in with
// a record of the app's own. slack and github offer the operator's client to every app.
func TestOnlyAChannelSignedByTheProviderAppMakesTheOperatorsClientTheAppsOwn(t *testing.T) {
	manifest := func(id string) core.Manifest {
		raw, err := fs.ReadFile(providers.FS, id+".yaml")
		require.NoError(t, err)
		parsed, err := core.ParseManifest(raw)
		require.NoError(t, err)
		return parsed
	}

	require.True(t, usesOwnClient(manifest("slack_bot")))
	require.False(t, usesOwnClient(manifest("slack")))
	require.False(t, usesOwnClient(manifest("github")))
}
