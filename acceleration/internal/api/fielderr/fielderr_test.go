package fielderr

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
)

func TestErrorsPrefixAndValueRedaction(t *testing.T) {
	long := strings.Repeat("a", quote.Limit+1)
	errs := List(
		Invalid("team", "is malformed", "fin:ance"),
		Invalid("api_key", "is invalid", "sk-secret"),
		Invalid("auth.token", "is expired", "tok_123"),
		Invalid("password", "is too short", "pw"),
		Invalid("client_secret", "is wrong", "sec"),
		Invalid("note", "is too long", long),
		Invalid("custom", "is invalid", map[string]any{"k": "v"}),
		Invalid("items", "is invalid", []string{"a"}),
		Invalid("", "whole body is wrong", "ignored"),
		nil,
	)

	prefixed := errs.Prefix("body")
	require.Equal(t,
		"validation failed: "+
			"is malformed (body.team: fin:ance); "+
			"is invalid (body.api_key); "+
			"is expired (body.auth.token); "+
			"is too short (body.password); "+
			"is wrong (body.client_secret); "+
			"is too long (body.note); "+
			"is invalid (body.custom); "+
			"is invalid (body.items); "+
			"whole body is wrong (body)",
		prefixed.Error(),
	)
	require.Equal(t, "team", errs[0].Field, "Prefix returns a copy and leaves the receiver untouched")

	require.NoError(t, Prefix("body", nil))
	sentinel := errors.New("other")
	require.Same(t, sentinel, Prefix("body", sentinel))
	require.Equal(t, "validation failed: is malformed (query.cursor: bad)",
		Prefix("query", List(Invalid("cursor", "is malformed", "bad"))).Error())
}

func TestBlankAndErrHelpers(t *testing.T) {
	require.Nil(t, Blank("name", "support", "needs a name"))
	require.NotNil(t, Blank("name", "   ", "needs a name"))

	require.NoError(t, List(nil, Blank("name", "ok", "needs a name")).Err())
	err := List(Blank("name", " ", "needs a name")).Err()
	require.Error(t, err)
	require.Equal(t, "validation failed: needs a name (name)", err.Error())
}
