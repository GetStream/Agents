package schema

import (
	"reflect"

	"github.com/danielgtaylor/huma/v2"
)

// OptionalParam is a query parameter a request may leave out. Huma takes no pointer for one,
// and a handler still needs to tell absent from the zero value.
type OptionalParam[T any] struct {
	Value T
	Set   bool
}

func (o OptionalParam[T]) Schema(registry huma.Registry) *huma.Schema {
	schema := huma.SchemaFromType(registry, reflect.TypeFor[T]())
	schema.Nullable = false
	// A Go int is documented as a plain integer, which clients have always been generated
	// from; int64 says so itself.
	if reflect.TypeFor[T]().Kind() == reflect.Int {
		schema.Format = ""
	}
	return schema
}

func (o *OptionalParam[T]) Receiver() reflect.Value {
	return reflect.ValueOf(o).Elem().Field(0)
}

func (o *OptionalParam[T]) OnParamSet(set bool, _ any) {
	o.Set = set
}

// Ptr is the value when the request named one, and nil when it left it out.
func (o OptionalParam[T]) Ptr() *T {
	if !o.Set {
		return nil
	}
	value := o.Value
	return &value
}
