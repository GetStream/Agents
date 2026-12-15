package api

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// renderedList is the list under key at the root of the rendered spec.
func renderedList(t *testing.T, key string) []map[string]any {
	rendered, err := Spec()
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, yaml.Unmarshal(rendered, &document))
	items, _ := document[key].([]any)
	var list []map[string]any
	for _, item := range items {
		list = append(list, item.(map[string]any))
	}
	return list
}

func byKey(list []map[string]any, key, value string) map[string]any {
	for _, item := range list {
		if item[key] == value {
			return item
		}
	}
	return nil
}

// The docs page gets each code and its status from the spec.
func TestTheSpecListsTheErrorCodesWithTheirStatus(t *testing.T) {
	codes := renderedList(t, "x-error-codes")

	require.Equal(t, 409, byKey(codes, "code", "no_limit")["status"])
	require.NotEmpty(t, byKey(codes, "code", "no_limit")["description"])
	require.NotNil(t, byKey(codes, "code", "content_filtered"))
	require.NotContains(t, byKey(codes, "code", "content_filtered"), "status", "no error response contains it")
	for _, code := range []string{"credit_not_found", "key_refused", "sku_in_use"} {
		require.Nil(t, byKey(codes, "code", code), "%s is not an error code that a user of the API gets", code)
	}
}

func TestTheSpecListsTheErrorCodesByStatusThenStoredCodesLast(t *testing.T) {
	codes := renderedList(t, "x-error-codes")

	require.NotEmpty(t, codes)
	last, stored := 0, false
	for _, item := range codes {
		status, has := item["status"].(int)
		if !has {
			stored = true
			continue
		}
		require.False(t, stored, "%s has a status and follows a code with status 0", item["code"])
		require.GreaterOrEqual(t, status, last, item["code"])
		last = status
	}
	require.True(t, stored)
}

// The docs page gets the table of the types from the spec.
func TestTheSpecListsEachErrorTypeWithItsStatusAndDefaultCode(t *testing.T) {
	types := renderedList(t, "x-error-types")

	require.Len(t, types, 15)
	require.Equal(t, map[string]any{"type": "payment_required", "status": 402, "code": "payment_required"},
		byKey(types, "type", "payment_required"))
	require.Equal(t, map[string]any{"type": "internal", "status": 500, "code": "internal_error"},
		byKey(types, "type", "internal"))
}

func TestTheCodeFieldIsOneSentenceThatLinksToTheErrorCodesPage(t *testing.T) {
	rendered, err := Spec()
	require.NoError(t, err)
	var document struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Description string `yaml:"description"`
				} `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	require.NoError(t, yaml.Unmarshal(rendered, &document))
	description := document.Components.Schemas["ErrorDetail"].Properties["code"].Description

	require.Contains(t, description, "https://getstream.io/agents/docs/api/errors/")
	require.True(t, strings.HasSuffix(description, "."), description)
	require.NotContains(t, description, ". ", "one sentence")
}
