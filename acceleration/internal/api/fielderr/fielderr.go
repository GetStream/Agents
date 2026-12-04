// Package fielderr builds the field-level refusals a request's Validate method returns, with no
// dependency on the HTTP transport.
package fielderr

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
)

// Error is a refusal of one field of a request. Field is the path relative to the validated
// value (e.g. "return_url", "phone.voicemail.message", "query.limit"), or empty for the value
// itself. Value is what the caller sent, omitted from rendered messages when nil, long,
// structured or sensitive.
type Error struct {
	Field   string
	Message string
	Value   any
}

func (e Error) Error() string { return Errors{e}.Error() }

// Errors is the list of field refusals returned by a request's Validate method.
type Errors []Error

// Error renders e as a single caller-facing validation message, omitting sensitive, structured
// or long values.
func (e Errors) Error() string {
	parts := make([]string, 0, len(e))
	for _, item := range e {
		switch {
		case item.Field == "":
			parts = append(parts, item.Message)
		case showValue(item.Field, item.Value):
			parts = append(parts, fmt.Sprintf("%s (%s: %v)", item.Message, item.Field, item.Value))
		default:
			parts = append(parts, fmt.Sprintf("%s (%s)", item.Message, item.Field))
		}
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// Err returns nil when e is empty, so callers can write: return fielderr.List(...).Err().
func (e Errors) Err() error {
	if len(e) == 0 {
		return nil
	}
	return e
}

// Prefix returns a copy of e with prefix prepended to every field location.
func (e Errors) Prefix(prefix string) Errors {
	if prefix == "" || len(e) == 0 {
		return e
	}
	out := make(Errors, len(e))
	for i, item := range e {
		item.Field = joinLocation(prefix, item.Field)
		out[i] = item
	}
	return out
}

// Prefix prepends prefix to every field location when err is fielderr.Errors, leaving nil and
// any other error (such as apierr.APIError) unchanged.
func Prefix(prefix string, err error) error {
	if err == nil {
		return nil
	}
	if errs, ok := errors.AsType[Errors](err); ok {
		return errs.Prefix(prefix)
	}
	return err
}

// Invalid is a refusal of one field of a request.
func Invalid(field, message string, value any) *Error {
	return &Error{Field: field, Message: message, Value: value}
}

// List collects the non-nil refusals among items.
func List(items ...*Error) Errors {
	var found Errors
	for _, item := range items {
		if item != nil {
			found = append(found, *item)
		}
	}
	return found
}

// Blank refuses a required text that is empty or only spaces, which minLength counts
// as present and the stored value would not.
func Blank(field, text, message string) *Error {
	if strings.TrimSpace(text) != "" {
		return nil
	}
	return Invalid(field, message, nil)
}

func joinLocation(prefix, field string) string {
	switch {
	case prefix == "":
		return field
	case field == "":
		return prefix
	default:
		return prefix + "." + field
	}
}

func showValue(location string, value any) bool {
	if value == nil || location == "body" {
		return false
	}
	lower := strings.ToLower(location)
	for _, sensitive := range []string{"secret", "token", "password", "api_key"} {
		if strings.Contains(lower, sensitive) {
			return false
		}
	}
	if text, ok := value.(string); ok && len(text) > quote.Limit {
		return false
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Map, reflect.Slice, reflect.Array, reflect.Struct, reflect.Pointer, reflect.Interface:
		return false
	}
	return true
}
