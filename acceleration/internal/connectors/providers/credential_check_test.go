package providers_test

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/providers"
)

// Each channel connector that takes a bearer token names the read a validate checks it with,
// resolved for a connection's inputs to the URL its vendor page gives (the file's comments).
// Instacart names none: its MCP server lists its tools without a credential, and its only
// documented read needs a query string, which a template cannot carry.
func TestTheBearerChannelsNameTheReadThatChecksTheirToken(t *testing.T) {
	for _, check := range []struct {
		id, input, value, want string
	}{
		{"whatsapp", "phone_number_id", "200000000000001", "https://graph.facebook.com/v25.0/200000000000001/whatsapp_business_profile"},
		{"telnyx", "phone_number", "+17735550002", "https://api.telnyx.com/v2/messaging_profiles"},
		{"linq", "phone_number", "+12025550100", "https://api.linqapp.com/api/partner/v3/phone_numbers"},
	} {
		raw, err := fs.ReadFile(providers.FS, check.id+".yaml")
		require.NoError(t, err)
		manifest, err := core.ParseManifest(raw)
		require.NoError(t, err)

		resolved, err := manifest.Resolve("bearer", map[string]string{check.input: check.value}, nil)

		require.NoError(t, err, check.id)
		require.Equal(t, check.want, resolved.Endpoints[core.CredentialCheck], check.id)
	}
	raw, err := fs.ReadFile(providers.FS, "instacart.yaml")
	require.NoError(t, err)
	manifest, err := core.ParseManifest(raw)
	require.NoError(t, err)
	require.NotContains(t, manifest.Endpoints, core.CredentialCheck)
}
