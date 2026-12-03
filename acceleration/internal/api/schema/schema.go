// Package schema holds wire types shared across API features and Huma schema helpers.
package schema

import "github.com/danielgtaylor/huma/v2"

// NamedEnum declares a string enum as a schema of its own, where a Huma enum tag would
// repeat the values inline on every field using it, and returns the reference to it.
func NamedEnum(registry huma.Registry, name, description string, values ...string) *huma.Schema {
	enum := make([]any, 0, len(values))
	for _, value := range values {
		enum = append(enum, value)
	}
	schema := &huma.Schema{Type: huma.TypeString, Description: description, Enum: enum}
	schema.PrecomputeMessages()
	registry.Map()[name] = schema
	return &huma.Schema{Ref: "#/components/schemas/" + name}
}
