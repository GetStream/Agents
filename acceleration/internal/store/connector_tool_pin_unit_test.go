package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun/dialect/pgdialect"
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

var pinnedDefinition = PinnedDefinition{SchemaDigest: "d1", Description: "Searches the issues."}

func TestAPinKeepsTheDefinitionOfItsOwnDigest(t *testing.T) {
	kept, found := ConnectorToolPin{SchemaDigest: "d1", Definition: &pinnedDefinition}.KeptDefinition()
	require.True(t, found)
	require.Equal(t, pinnedDefinition, kept)
}

func TestAPinWhoseDigestMovedWithoutItsDefinitionKeepsNoDefinition(t *testing.T) {
	_, found := ConnectorToolPin{SchemaDigest: "d2", Definition: &pinnedDefinition}.KeptDefinition()
	require.False(t, found, "a router of the release before moved the digest without the definition")
}

func TestAPinWithNoDefinitionKeepsNoDefinition(t *testing.T) {
	_, found := ConnectorToolPin{SchemaDigest: "d1"}.KeptDefinition()
	require.False(t, found, "a pin from before pins kept definitions")
}

// TestAPinMoveWritesADefinitionAsBunWritesJSONB: a NUL becomes the text \u0000, and a description
// that holds that text already keeps it as it is.
func TestAPinMoveWritesADefinitionAsBunWritesJSONB(t *testing.T) {
	for _, description := range []string{"Searches the docs.", "Searches\x00 the docs.", `Searches\u0000 the docs.`,
		`C:\\docs`, "Quotes \"ids\" whole.", "Trailing \\"} {
		raw, err := json.Marshal(PinnedDefinition{SchemaDigest: "d1", Description: description})
		require.NoError(t, err)
		bun := string(pgdialect.New().AppendJSON(nil, raw))

		require.Equal(t, strings.TrimSuffix(strings.TrimPrefix(bun, "'"), "'"), jsonbText(raw), description)
	}
}
