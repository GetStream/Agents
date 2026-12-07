package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/jsonkeys"
)

// JSONFormatSuite covers the JSON format Huma reads request bodies with (jsonFormat).
type JSONFormatSuite struct {
	suite.Suite
}

func TestJSONFormatSuite(t *testing.T) {
	suite.Run(t, new(JSONFormatSuite))
}

// Defect: a body whose field has the wrong type handed to the handler as a zero value.
func (s *JSONFormatSuite) TestABodyThatDoesNotDecodeIntoTheRequestIsRefused() {
	var request struct {
		Name string `json:"name"`
	}

	err := jsonFormat.Unmarshal([]byte(`{"name":5}`), &request)

	_, mismatch := errors.AsType[*json.UnmarshalTypeError](err)
	s.True(mismatch, "%v", err)
}

// Defect: a repeat refused at the schema check's decode, which Huma answers as a body that does not parse.
func (s *JSONFormatSuite) TestTheDecodeForTheSchemaCheckLeavesARepeatToTheNextDecode() {
	var forSchema any
	s.Require().NoError(jsonFormat.Unmarshal([]byte(`{"name":"a","NAME":"b"}`), &forSchema))
	s.Equal(map[string]any{"name": "a", "NAME": "b"}, forSchema)

	var request struct {
		Name string `json:"name"`
	}
	err := jsonFormat.Unmarshal([]byte(`{"name":"a","NAME":"b"}`), &request)
	_, repeated := errors.AsType[*jsonkeys.RepeatedKeyError](err)
	s.True(repeated)
}

// Defect: a caller's own keys in a map refused, though encoding/json keeps each of them.
func (s *JSONFormatSuite) TestTheKeysOfAMapInTheBodyAreKeptAsSent() {
	var request struct {
		Custom map[string]string `json:"custom"`
	}

	s.Require().NoError(jsonFormat.Unmarshal([]byte(`{"custom":{"userId":"a","userid":"b"}}`), &request))
	s.Equal(map[string]string{"userId": "a", "userid": "b"}, request.Custom)
}

// objectsCheckSkips are the objects of request schemas whose keys jsonkeys.Check does not read, each with the reason
// that a key in another case is no risk there.
var objectsCheckSkips = map[string]string{
	"querySessions body.filter": "SessionFilter reads its keys with its own UnmarshalJSON, by their exact names only",
	"uploadKnowledgeFile body":  "the upload is a multipart form read by hand, not a JSON body",
}

// Defect: a request type that puts an object with properties in its schema on a Go type that is not a struct, such as
// a type with its own UnmarshalJSON or a json.RawMessage a handler decodes later. jsonkeys.Check does not read the
// keys of such an object, so two keys for one field there would reach the handler unchecked.
func (s *JSONFormatSuite) TestEveryObjectInARequestSchemaFillsAStruct() {
	document := (&Server{}).newAPI(chi.NewRouter()).OpenAPI()
	walker := schemaWalker{registry: document.Components.Schemas, skips: objectsCheckSkips, seen: map[string]bool{}}
	for _, item := range document.Paths {
		for _, operation := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if operation == nil || operation.RequestBody == nil {
				continue
			}
			for _, content := range operation.RequestBody.Content {
				if content.Schema == nil {
					continue
				}
				var goType reflect.Type
				if content.Schema.Ref != "" {
					goType = walker.registry.TypeFromRef(content.Schema.Ref)
				}
				walker.walk(operation.OperationID, "body", content.Schema, goType, 0)
			}
		}
	}

	s.Empty(walker.problems)
	s.ElementsMatch(slices.Collect(maps.Keys(objectsCheckSkips)), slices.Collect(maps.Keys(walker.seen)),
		"every skipped object is still in a schema")
}

// schemaWalker walks a request schema next to the Go type its body decodes into.
type schemaWalker struct {
	registry huma.Registry
	skips    map[string]string
	seen     map[string]bool
	problems []string
}

func (w *schemaWalker) walk(operation, path string, schema *huma.Schema, goType reflect.Type, depth int) {
	if schema == nil || depth > 30 {
		return
	}
	if schema.Ref != "" {
		schema = w.registry.SchemaFromRef(schema.Ref)
	}
	for _, sub := range slices.Concat(schema.OneOf, schema.AnyOf, schema.AllOf) {
		w.walk(operation, path, sub, goType, depth+1)
	}
	goType = decodedContainer(goType)
	if len(schema.Properties) > 0 {
		if where := operation + " " + path; w.skips[where] != "" {
			w.seen[where] = true
			return
		}
		if goType == nil || goType.Kind() != reflect.Struct {
			w.problems = append(w.problems, fmt.Sprintf("%s %s: the schema has properties but the Go type is %v",
				operation, path, goType))
			return
		}
		for name, property := range schema.Properties {
			field, ok := fieldNamed(goType, name)
			if !ok {
				w.problems = append(w.problems, fmt.Sprintf("%s %s.%s: no field of %v has this name",
					operation, path, name, goType))
				continue
			}
			w.walk(operation, path+"."+name, property, field, depth+1)
		}
	}
	if schema.Items != nil && goType != nil && (goType.Kind() == reflect.Slice || goType.Kind() == reflect.Array) {
		w.walk(operation, path+"[]", schema.Items, goType.Elem(), depth+1)
	}
	if values, ok := schema.AdditionalProperties.(*huma.Schema); ok && goType != nil && goType.Kind() == reflect.Map {
		w.walk(operation, path+".*", values, goType.Elem(), depth+1)
	}
}

// decodedContainer is the struct, map, slice or array type that encoding/json fills for a value of type t, through
// any pointers, and nil when it fills none of them or the type decodes itself.
func decodedContainer(t reflect.Type) reflect.Type {
	unmarshaler := reflect.TypeFor[json.Unmarshaler]()
	for t != nil {
		if t.Implements(unmarshaler) || reflect.PointerTo(t).Implements(unmarshaler) {
			return nil
		}
		switch t.Kind() {
		case reflect.Pointer:
			t = t.Elem()
		case reflect.Struct, reflect.Map, reflect.Slice, reflect.Array:
			return t
		default:
			return nil
		}
	}
	return nil
}

// fieldNamed is the type of the field of t whose json name is name.
func fieldNamed(t reflect.Type, name string) (reflect.Type, bool) {
	for _, field := range reflect.VisibleFields(t) {
		tag := field.Tag.Get("json")
		jsonName, _, _ := strings.Cut(tag, ",")
		if !field.IsExported() || tag == "-" || field.Anonymous && jsonName == "" {
			continue
		}
		if jsonName == "" {
			jsonName = field.Name
		}
		if jsonName == name {
			return field.Type, true
		}
	}
	return nil, false
}
