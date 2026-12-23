package store

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConnectorToolPinValidate(t *testing.T) {
	valid := func() ConnectorToolPin {
		return ConnectorToolPin{ConnectionID: "connection", ToolName: "create_issue", SchemaDigest: "d1"}
	}
	pin := valid()
	require.NoError(t, pin.Validate())

	for field, broken := range map[string]func(*ConnectorToolPin){
		"connection_id": func(p *ConnectorToolPin) { p.ConnectionID = "" },
		"tool_name":     func(p *ConnectorToolPin) { p.ToolName = "" },
		"schema_digest": func(p *ConnectorToolPin) { p.SchemaDigest = "" },
	} {
		pin := valid()
		broken(&pin)
		var invalid *ValidationError
		require.True(t, errors.As(pin.Validate(), &invalid), field)
		require.Equal(t, field, invalid.Field)
	}
}

func TestAPinKeepsOnlyADefinitionOfItsOwnDigest(t *testing.T) {
	definition := PinnedDefinition{SchemaDigest: "d1", Description: "Searches the issues."}

	kept, found := ConnectorToolPin{SchemaDigest: "d1", Definition: &definition}.KeptDefinition()
	require.True(t, found)
	require.Equal(t, definition, kept)

	_, found = ConnectorToolPin{SchemaDigest: "d2", Definition: &definition}.KeptDefinition()
	require.False(t, found, "a router of the release before moved the digest without the definition")

	_, found = ConnectorToolPin{SchemaDigest: "d1"}.KeptDefinition()
	require.False(t, found, "a pin from before pins kept definitions")
}
