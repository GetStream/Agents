// Package humabind registers transport-free endpoint controllers on a Huma API.
package humabind

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
)

// ClientAccessibleExtension is the OpenAPI extension marking operations an end user's
// device may reach.
const ClientAccessibleExtension = "x-client-accessible"

// Option adjusts the generated Huma operation for transport-specific settings.
type Option func(*huma.Operation)

// Interceptor refuses a request before its handler runs. The input is a pointer to the request.
type Interceptor func(ctx context.Context, input any) error

// InterceptorFor returns the interceptor of an operation, or nil when it needs none.
type InterceptorFor func(operation huma.Operation, input reflect.Type) Interceptor

// API is the Huma API controllers are registered on.
type API struct {
	huma.API
	// Interceptors run in order before every controller.
	Interceptors []InterceptorFor
}

// Intercept runs the operation's interceptors in order before handler. The first error is
// the answer.
func Intercept[Input, Output any](operation huma.Operation, interceptors []InterceptorFor, handler func(context.Context, *Input) (*Output, error)) func(context.Context, *Input) (*Output, error) {
	var needed []Interceptor
	for _, interceptorFor := range interceptors {
		if interceptor := interceptorFor(operation, reflect.TypeFor[Input]()); interceptor != nil {
			needed = append(needed, interceptor)
		}
	}
	if len(needed) == 0 {
		return handler
	}
	return func(ctx context.Context, input *Input) (*Output, error) {
		for _, interceptor := range needed {
			if err := interceptor(ctx, input); err != nil {
				return nil, err
			}
		}
		return handler(ctx, input)
	}
}

// register binds a controller onto api at method and path.
func register[Input, Output any](api API, method, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	op := operation(method, path, c.Spec(), opts...)
	huma.Register(api.API, op, Intercept(op, api.Interceptors, c.Handle))
}

// Get registers a GET controller.
func Get[Input, Output any](api API, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	register(api, http.MethodGet, path, c, opts...)
}

// Post registers a POST controller.
func Post[Input, Output any](api API, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	register(api, http.MethodPost, path, c, opts...)
}

// Put registers a PUT controller.
func Put[Input, Output any](api API, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	register(api, http.MethodPut, path, c, opts...)
}

// Patch registers a PATCH controller.
func Patch[Input, Output any](api API, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	register(api, http.MethodPatch, path, c, opts...)
}

// Delete registers a DELETE controller.
func Delete[Input, Output any](api API, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	register(api, http.MethodDelete, path, c, opts...)
}

// ErrorResponse is a failure an operation describes in words of its own, answered in the
// Error shape every other failure is.
func ErrorResponse(description string) *huma.Response {
	return &huma.Response{
		Description: description,
		Content: map[string]*huma.MediaType{
			"application/json": {Schema: &huma.Schema{Ref: "#/components/schemas/ErrorResponse"}},
		},
	}
}

func operation(method, path string, spec endpoint.Spec, opts ...Option) huma.Operation {
	op := huma.Operation{
		OperationID: spec.Name,
		Method:      method,
		Path:        path,
		Summary:     spec.Summary,
		Description: spec.Description,
		Tags:        spec.Tags,
		Deprecated:  spec.Deprecated,
	}
	if spec.Status != 0 {
		op.DefaultStatus = spec.Status
	}
	if spec.StatusDescription != "" {
		status := spec.Status
		if status == 0 {
			status = http.StatusOK
		}
		if op.Responses == nil {
			op.Responses = map[string]*huma.Response{}
		}
		op.Responses[strconv.Itoa(status)] = &huma.Response{Description: spec.StatusDescription}
	}
	switch spec.Access {
	case endpoint.AccessServerOnly:
	case endpoint.AccessClientAccessible:
		op.Extensions = map[string]any{ClientAccessibleExtension: true}
	default:
		panic(fmt.Sprintf("humabind: unknown access %q on %s %s", spec.Access, method, path))
	}
	for code, desc := range spec.Errors {
		if desc == "" {
			op.Errors = append(op.Errors, code)
			continue
		}
		if op.Responses == nil {
			op.Responses = map[string]*huma.Response{}
		}
		op.Responses[strconv.Itoa(code)] = ErrorResponse(desc)
	}
	slices.Sort(op.Errors)
	for _, opt := range opts {
		opt(&op)
	}
	return op
}
