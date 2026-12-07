// Package valuerule adds the router's own value rules, the ones Huma has no tag for, to the
// schema Huma checks a request body against. A field names them in a validate tag.
package valuerule

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Tag names the rules of a string field, as a comma list:
//
//	Name string `json:"name" validate:"notblank"`
const Tag = "validate"

// rules maps each rule name to what it adds to the schema of a string field. Huma checks what
// it adds, so a refusal comes in the same 400 validation_failed as Huma's own tags.
var rules = map[string]func(*huma.Schema){
	// minLength:"1" lets "   " through, so a text that must say something needs a character
	// that is not a space. Go's \s knows only ASCII spaces, so the class adds the rest of what
	// strings.TrimSpace removes (the vertical tab, U+0085 and every Unicode space), which is
	// what the store trims a text to.
	"notblank": func(s *huma.Schema) {
		s.Pattern = `[^\s\v\x85\p{Z}]`
		s.PatternDescription = "not blank"
	},
}

// Check returns an error when a validate tag names a rule this package does not have.
func Check(value string) error {
	for name := range strings.SplitSeq(value, ",") {
		if _, ok := rules[name]; !ok {
			return fmt.Errorf("there is no validate rule %q", name)
		}
	}
	return nil
}

// ApplyToOperation adds the rules of the fields of an operation's request body to their schemas.
// It is a huma.AddOpFunc, so the rules are in place before a request is served.
func ApplyToOperation(document *huma.OpenAPI, operation *huma.Operation) {
	if operation.RequestBody == nil {
		return
	}
	for _, content := range operation.RequestBody.Content {
		Apply(document.Components.Schemas, content.Schema)
	}
}

// Apply adds the rules of the fields of s, and of the schemas it holds, to their schemas. It
// panics on a tag it cannot apply, as Huma does on a bad tag of its own, so the mistake stops
// the router from starting.
func Apply(registry huma.Registry, s *huma.Schema) {
	walk(registry, s, map[string]bool{})
}

func walk(registry huma.Registry, s *huma.Schema, seen map[string]bool) {
	if s == nil {
		return
	}
	if s.Ref != "" {
		if seen[s.Ref] {
			return
		}
		seen[s.Ref] = true
		target := registry.SchemaFromRef(s.Ref)
		if t := registry.TypeFromRef(s.Ref); t != nil {
			applyFields(t, target)
		}
		walk(registry, target, seen)
		return
	}
	walk(registry, s.Items, seen)
	for _, group := range [][]*huma.Schema{s.OneOf, s.AnyOf, s.AllOf} {
		for _, member := range group {
			walk(registry, member, seen)
		}
	}
	walk(registry, s.Not, seen)
	if values, ok := s.AdditionalProperties.(*huma.Schema); ok {
		walk(registry, values, seen)
	}
	for _, property := range s.Properties {
		walk(registry, property, seen)
	}
}

// applyFields adds the rules of each field of t to its property in s.
func applyFields(t reflect.Type, s *huma.Schema) {
	for name, field := range fields(t) {
		value, ok := field.Tag.Lookup(Tag)
		if !ok {
			continue
		}
		if err := Check(value); err != nil {
			panic(fmt.Errorf("valuerule: %s.%s: %w", t, field.Name, err))
		}
		if field.Type != reflect.TypeFor[string]() && field.Type != reflect.TypeFor[*string]() {
			panic(fmt.Errorf("valuerule: %s.%s: a validate rule fits only a string or *string, not %s", t, field.Name, field.Type))
		}
		property := s.Properties[name]
		if property == nil {
			panic(fmt.Errorf("valuerule: %s.%s: the schema has no property %q to write the rule into", t, field.Name, name))
		}
		if _, ok := field.Tag.Lookup("pattern"); ok {
			panic(fmt.Errorf("valuerule: %s.%s: the field has a pattern tag already, and a rule would replace it", t, field.Name))
		}
		for rule := range strings.SplitSeq(value, ",") {
			rules[rule](property)
		}
		property.PrecomputeMessages()
	}
}

// fields maps the JSON name of each property of struct t to its field. A struct embedded without
// a JSON name gives its fields to t, and t's own field of the same name wins, as Huma reads them.
func fields(t reflect.Type) map[string]reflect.StructField {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	found := map[string]reflect.StructField{}
	if t.Kind() != reflect.Struct {
		return found
	}
	var embedded []reflect.StructField
	for field := range t.Fields() {
		if !field.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		switch {
		case field.Anonymous && name == "":
			embedded = append(embedded, field)
		case name == "-":
		case name == "":
			found[field.Name] = field
		default:
			found[name] = field
		}
	}
	for _, field := range embedded {
		for name, inner := range fields(field.Type) {
			if _, taken := found[name]; !taken {
				found[name] = inner
			}
		}
	}
	return found
}
