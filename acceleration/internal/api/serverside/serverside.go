// Package serverside refuses the request fields only a backend may send when an end user's
// device sends them. Package api runs it before every handler, and a payload package runs it
// first in its own checks, so a device is told it may not send a field before it is told how to
// fix one.
package serverside

import (
	"context"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
)

// Tag marks a request field only a server-side caller may send:
//
//	History *[]HistoryMessage `json:"history,omitempty" serverside:"true"`
//
// The field is a pointer, slice, map or interface, so that nil is "not sent": any other
// field cannot say whether a caller sent its zero value (TestRequestsFollowTheValidationRules).
const Tag = "serverside"

// Marked reports whether field carries Tag.
func Marked(field reflect.StructField) bool {
	return field.Tag.Get(Tag) == "true"
}

// Field is a field of a request type marked serverside.
type Field struct {
	// Location is where the field is, as a refusal names it.
	Location string
	Kind     reflect.Kind
}

// FieldsOf lists the fields marked serverside in a request type and the types it holds.
func FieldsOf(request reflect.Type) []Field {
	return collect(request, "", map[reflect.Type]bool{})
}

// Refuse is the failure a request is refused with when a caller that is not server-side sent a
// field marked serverside. It names every such field.
func Refuse(ctx context.Context, request any) (apierr.APIError, bool) {
	if reqctx.ServerSideFrom(ctx) {
		return apierr.APIError{}, false
	}
	found := sent(reflect.ValueOf(request), "", nil)
	if len(found) == 0 {
		return apierr.APIError{}, false
	}
	messages := make([]string, 0, len(found))
	for _, detail := range found {
		messages = append(messages, "field "+detail.Location+" "+detail.Message)
	}
	return apierr.APIError{
		Type:    apierr.ErrorTypePermission,
		Code:    apierr.CodeServerSideOnly,
		Message: strings.Join(messages, "; "),
	}, true
}

// sent is the fields marked serverside that value holds, located by the names a request spells
// them with.
func sent(value reflect.Value, at string, found []*huma.ErrorDetail) []*huma.ErrorDetail {
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !value.IsNil() {
			found = sent(value.Elem(), at, found)
		}
	case reflect.Slice, reflect.Array:
		for i := range value.Len() {
			found = sent(value.Index(i), at+"["+strconv.Itoa(i)+"]", found)
		}
	case reflect.Map:
		if value.Type().Key().Kind() == reflect.String {
			keys := make([]string, 0, value.Len())
			for _, key := range value.MapKeys() {
				keys = append(keys, key.String())
			}
			slices.Sort(keys)
			for _, key := range keys {
				found = sent(value.MapIndex(reflect.ValueOf(key)), at+"["+key+"]", found)
			}
		}
	case reflect.Struct:
		for i := range value.NumField() {
			field := value.Type().Field(i)
			if !field.IsExported() {
				continue
			}
			where := location(at, field)
			switch {
			case !Marked(field):
				found = sent(value.Field(i), where, found)
			case isSent(value.Field(i)):
				found = append(found, &huma.ErrorDetail{
					Message:  "can only be sent using server-side authentication",
					Location: where,
				})
			}
		}
	}
	return found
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

// location is where field is, inside the value at parent. The Body of a request is the
// request's body itself, and embedding adds no name.
func location(parent string, field reflect.StructField) string {
	name := fieldName(field)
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

// fieldName is the name a field is sent under: its json name, else its query, header or path
// parameter's, else "".
func fieldName(field reflect.StructField) string {
	for _, tag := range []string{"json", "query", "header", "path"} {
		if name, _, _ := strings.Cut(field.Tag.Get(tag), ","); name != "" && name != "-" {
			return name
		}
	}
	return ""
}

func collect(t reflect.Type, at string, visiting map[reflect.Type]bool) []Field {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || visiting[t] {
		return nil
	}
	visiting[t] = true
	defer delete(visiting, t)
	var found []Field
	for field := range t.Fields() {
		if !field.IsExported() {
			continue
		}
		where := location(at, field)
		if Marked(field) {
			found = append(found, Field{Location: where, Kind: field.Type.Kind()})
			continue
		}
		found = append(found, collect(field.Type, where, visiting)...)
	}
	return found
}
