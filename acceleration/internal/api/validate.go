package api

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
)

// How the router validates what a request sends, in the order a request meets it:
//
//   - The request's struct says what it takes: a required field is a value, an optional
//     one a pointer, and tags (minimum, enum, pattern, maxItems, ...) bound it. Huma
//     validates all of it before a handler runs and answers a 400 validation_failed.
//   - A field only a backend may send carries a serverside tag. register refuses a request
//     an end user's device sent it in, with a 403, before the handler runs.
//   - A rule a tag cannot say, such as two fields that exclude each other or a value that
//     has to parse, is a huma.Resolver on the request type. It returns huma.ErrorDetails
//     located at the field, so the caller reads which field is wrong and why.
//
// A handler is left with what only stored state can decide.

// serverSideTag marks a request field only a server-side caller may send:
//
//	History *[]HistoryMessage `json:"history,omitempty" serverside:"true"`
//
// The field is a pointer, slice, map or interface, so that nil is "not sent": any other
// field cannot say whether a caller sent its zero value (TestRequestsFollowTheValidationRules).
const serverSideTag = "serverside"

func isServerSideField(field reflect.StructField) bool {
	return field.Tag.Get(serverSideTag) == "true"
}

// validators run in order before the handler of every operation, the ones register declares
// and the controllers humabind registers.
var validators = []humabind.ValidateFunc{
	validateServerSideFields,
}

// register declares an operation. Use it, not huma.Register, so that a field marked
// serverside is refused from a client-side caller without the handler checking it.
func register[I, O any](api huma.API, operation huma.Operation, handler func(context.Context, *I) (*O, error)) {
	humabind.RegisterOperation(api, operation, validators, handler)
}

// validateServerSideFields refuses a request when a caller that is not server-side sent a field
// marked serverside.
func validateServerSideFields(ctx context.Context, input any) error {
	if ServerSideFrom(ctx) || len(serverSideFieldsOf(reflect.TypeOf(input))) == 0 {
		return nil
	}
	if failure, refused := refuseServerSideFields(ctx, input); refused {
		return failure
	}
	return nil
}

// refuseServerSideFields is the failure a request is refused with when a caller that is not
// server-side sent a field marked serverside. It names every such field. The session
// socket reads its first frame itself and calls it too, so both refuse alike.
func refuseServerSideFields(ctx context.Context, request any) (APIError, bool) {
	if ServerSideFrom(ctx) {
		return APIError{}, false
	}
	sent := sentServerSideFields(reflect.ValueOf(request), "", nil)
	if len(sent) == 0 {
		return APIError{}, false
	}
	messages := make([]string, 0, len(sent))
	for _, detail := range sent {
		messages = append(messages, "field "+detail.Location+" "+detail.Message)
	}
	return APIError{Type: ErrorTypePermission, Code: codeServerSideOnly, Message: strings.Join(messages, "; ")}, true
}

// validationRefusal is the failure a request is refused with for the errors its Resolve returned, as
// Huma answers them: an APIError is answered as it is, for a refusal that has a status or a
// code of its own, and the rest, huma.ErrorDetails, are a 400 validation_failed naming each.
func validationRefusal(problems []error) APIError {
	for _, problem := range problems {
		if failure, ok := errors.AsType[APIError](problem); ok {
			return failure
		}
	}
	failure, _ := huma.NewError(http.StatusUnprocessableEntity, "validation failed", problems...).(APIError)
	return failure
}

// bodyFieldRefusal is the 400 validation_failed for one field of the request body. A handler uses
// it when the rule needs stored state, which a Resolve method cannot read. With a nil value, the
// message names the field and no value.
func bodyFieldRefusal(field, message string, value any) APIError {
	var prefix huma.PathBuffer
	prefix.Push("body")
	return validationRefusal([]error{invalid(&prefix, field, message, value)})
}

// sentServerSideFields is the fields marked serverside that value holds, located by the
// names a request spells them with.
func sentServerSideFields(value reflect.Value, at string, sent []*huma.ErrorDetail) []*huma.ErrorDetail {
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !value.IsNil() {
			sent = sentServerSideFields(value.Elem(), at, sent)
		}
	case reflect.Slice, reflect.Array:
		for i := range value.Len() {
			sent = sentServerSideFields(value.Index(i), at+"["+strconv.Itoa(i)+"]", sent)
		}
	case reflect.Map:
		if value.Type().Key().Kind() == reflect.String {
			keys := make([]string, 0, value.Len())
			for _, key := range value.MapKeys() {
				keys = append(keys, key.String())
			}
			slices.Sort(keys)
			for _, key := range keys {
				sent = sentServerSideFields(value.MapIndex(reflect.ValueOf(key)), at+"["+key+"]", sent)
			}
		}
	case reflect.Struct:
		for i := range value.NumField() {
			field := value.Type().Field(i)
			if !field.IsExported() {
				continue
			}
			where := fieldLocation(at, field)
			switch {
			case !isServerSideField(field):
				sent = sentServerSideFields(value.Field(i), where, sent)
			case isSent(value.Field(i)):
				sent = append(sent, &huma.ErrorDetail{
					Message:  "can only be sent using server-side authentication",
					Location: where,
				})
			}
		}
	}
	return sent
}

// isSent is whether a caller sent the field: a pointer, slice, map or interface that is not
// nil, or a value that is not its zero.
func isSent(value reflect.Value) bool {
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map:
		return !value.IsNil()
	}
	return !value.IsZero()
}

// fieldLocation is where field is, inside the value at parent. The Body of a request is the
// request's body itself, and embedding adds no name.
func fieldLocation(parent string, field reflect.StructField) string {
	name := requestFieldName(field)
	switch {
	case name == "" && (field.Name == "Body" || field.Anonymous):
		return parent
	case name == "":
		name = strings.ToLower(field.Name)
	}
	if parent == "" {
		return name
	}
	return parent + "." + name
}

// requestFieldName is the name a field is sent under: its json name, else its query, header
// or path parameter's, else "".
func requestFieldName(field reflect.StructField) string {
	for _, tag := range []string{"json", "query", "header", "path"} {
		if name, _, _ := strings.Cut(field.Tag.Get(tag), ","); name != "" && name != "-" {
			return name
		}
	}
	return ""
}

// serverSideField is a field of a request type marked serverside.
type serverSideField struct {
	// location is where the field is, as a refusal names it.
	location string
	kind     reflect.Kind
}

// serverSideFieldsOf lists the fields marked serverside in a request type and the types
// it holds.
func serverSideFieldsOf(request reflect.Type) []serverSideField {
	return collectServerSideFields(request, "", map[reflect.Type]bool{})
}

func collectServerSideFields(t reflect.Type, at string, visiting map[reflect.Type]bool) []serverSideField {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || visiting[t] {
		return nil
	}
	visiting[t] = true
	defer delete(visiting, t)
	var found []serverSideField
	for field := range t.Fields() {
		if !field.IsExported() {
			continue
		}
		where := fieldLocation(at, field)
		if isServerSideField(field) {
			found = append(found, serverSideField{location: where, kind: field.Type.Kind()})
			continue
		}
		found = append(found, collectServerSideFields(field.Type, where, visiting)...)
	}
	return found
}

// invalid is a refusal of one field of a request, for a Resolve to return. prefix is the
// path Huma gives the Resolve (body, or body.items[2]) and field the name inside it, which
// may be empty for the value at prefix itself. The value is what the caller sent: it is
// left out of the answer when it is long, structured or may be a secret
// (withoutRefusedValues).
func invalid(prefix *huma.PathBuffer, field, message string, value any) *huma.ErrorDetail {
	location := prefix.String()
	if field != "" {
		location = prefix.With(field)
	}
	return &huma.ErrorDetail{Message: message, Location: location, Value: value}
}

// problems is the errors a Resolve returns for the refusals among details, which are nil for
// a field that is fine.
func problems(details ...*huma.ErrorDetail) []error {
	var found []error
	for _, detail := range details {
		if detail != nil {
			found = append(found, detail)
		}
	}
	return found
}

// topLevelModelProblem refuses a model named beside the options rather than in them. The
// request types of the routed modalities declare model only to read it here: a client that
// sent one would otherwise be answered by a provider it did not choose.
func topLevelModelProblem(prefix *huma.PathBuffer, model any) *huma.ErrorDetail {
	if model == nil {
		return nil
	}
	return invalid(prefix, "model", "a request takes no top-level model: name it in options.target", nil)
}

// tagsProblem refuses cost labels a request's tags may not hold.
func tagsProblem(prefix *huma.PathBuffer, sent *map[string]string) *huma.ErrorDetail {
	if err := tagsSent(sent).Validate(); err != nil {
		return invalid(prefix, "tags", err.Error(), nil)
	}
	return nil
}

// problemOf is a refusal a domain package's validation made of the request as a whole, or of
// the field when it names one, and nil when err is nil.
func problemOf(prefix *huma.PathBuffer, field string, err error) *huma.ErrorDetail {
	if err == nil {
		return nil
	}
	return invalid(prefix, field, err.Error(), nil)
}

// blankProblem refuses a required text that is empty or only spaces, which minLength counts
// as there and the stored value would not.
func blankProblem(prefix *huma.PathBuffer, field, text, message string) *huma.ErrorDetail {
	if strings.TrimSpace(text) != "" {
		return nil
	}
	return invalid(prefix, field, message, nil)
}
