// Package fielderr builds the refusals a request type's Resolve returns, one per field, so that a
// payload package can write its rules without importing internal/api.
package fielderr

import (
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Invalid is a refusal of one field of a request, for a Resolve to return. prefix is the
// path Huma gives the Resolve (body, or body.items[2]) and field the name inside it, which
// may be empty for the value at prefix itself. The value is what the caller sent: it is
// left out of the answer when it is long, structured or may be a secret
// (withoutRefusedValues).
func Invalid(prefix *huma.PathBuffer, field, message string, value any) *huma.ErrorDetail {
	location := prefix.String()
	if field != "" {
		location = prefix.With(field)
	}
	return &huma.ErrorDetail{Message: message, Location: location, Value: value}
}

// List is the errors a Resolve returns for the refusals among details, which are nil for
// a field that is fine.
func List(details ...*huma.ErrorDetail) []error {
	var found []error
	for _, detail := range details {
		if detail != nil {
			found = append(found, detail)
		}
	}
	return found
}

// Blank refuses a required text that is empty or only spaces, which minLength counts
// as there and the stored value would not.
func Blank(prefix *huma.PathBuffer, field, text, message string) *huma.ErrorDetail {
	if strings.TrimSpace(text) != "" {
		return nil
	}
	return Invalid(prefix, field, message, nil)
}
