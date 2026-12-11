package api

import (
	"errors"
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

// A custom connector cannot declare a channel, so a bearer one that lists customer has no
// events to read and no client to store: no put can succeed, and the answer says so once.
func TestAConnectorThatReadsNoProviderAppsEventsAndNoClientRefusesEveryPut(t *testing.T) {
	manifest := core.Manifest{ID: "custom", Schemes: []string{"bearer"},
		Client: core.ClientPolicy{Registration: []core.ClientRegistrationMethod{core.ClientCustomer}}}
	for _, sent := range []ConnectorOAuthClientRequest{
		{},
		{ClientID: "client"},
		{ProviderAppID: "app", SigningSecret: "secret"},
	} {
		err := checkOAuthClient(manifest, sent)
		require.EqualError(t, err, `the connector with ID "custom" does not accept your own OAuth client`)
		_, isAPIError := errors.AsType[APIError](err)
		require.False(t, isAPIError)
	}
}

// The refusal is for a connector that neither reads a client nor gets a provider app's events:
// linq keeps its provider app and github (oauth2_code, no channel) keeps its client.
func TestAConnectorThatReadsAClientOrAProviderAppsEventsStillTakesAPut(t *testing.T) {
	manifest := func(id string) core.Manifest {
		raw, err := fs.ReadFile(providers.FS, id+".yaml")
		require.NoError(t, err)
		parsed, err := core.ParseManifest(raw)
		require.NoError(t, err)
		return parsed
	}

	require.NoError(t, checkOAuthClient(manifest("linq"), ConnectorOAuthClientRequest{ProviderAppID: "app", SigningSecret: "secret"}))
	require.NoError(t, checkOAuthClient(manifest("github"), ConnectorOAuthClientRequest{ClientID: "client", ClientSecret: "secret"}))
}
