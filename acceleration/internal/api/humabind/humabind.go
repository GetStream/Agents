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

// ValidateFunc refuses a request before its handler runs. It returns the error the request is
// answered with, or nil. The input is a pointer to the request.
type ValidateFunc func(ctx context.Context, input any) error

// Require refuses every request with err when ok is false.
func Require(ok bool, err error) ValidateFunc {
	return func(context.Context, any) error {
		if !ok {
			return err
		}
		return nil
	}
}

// Validators is a list of checks that run in order before a handler. The first error stops the
// rest and is the answer to the request.
type Validators []ValidateFunc

// Validate runs all the validators in order.
func (v Validators) Validate(ctx context.Context, input any) error {
	for _, validator := range v {
		if err := validator(ctx, input); err != nil {
			return err
		}
	}
	return nil
}

// API is the Huma API controllers are registered on.
type API struct {
	huma.API
	validators Validators
}

// New wraps delegate with validators that run in order before every controller registered on it.
func New(delegate huma.API, validators ...ValidateFunc) *API {
	return &API{
		API:        delegate,
		validators: slices.Clone(validators),
	}
}

// With returns a copy of the API whose controllers also run validators, after the ones the API already has. The API
// itself does not change.
func (a *API) With(validators ...ValidateFunc) *API {
	return &API{
		API:        a.API,
		validators: slices.Concat(a.validators, validators),
	}
}

// RegisterOperation registers handler on api. The validators run in order before it, and the
// first error is the answer.
func RegisterOperation[Input, Output any](api huma.API, operation huma.Operation, validators Validators, handler func(context.Context, *Input) (*Output, error)) {
	// huma.Register casts api to internal Huma types, which a wrapper hides.
	if a, ok := api.(*API); ok {
		api = a.API
	}
	huma.Register(api, operation, func(ctx context.Context, input *Input) (*Output, error) {
		if err := validators.Validate(ctx, input); err != nil {
			return nil, err
		}
		return handler(ctx, input)
	})
}

// register binds a controller onto api at method and path.
func register[Input, Output any](api *API, method, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	validators := api.validators
	if authz, ok := any(c).(endpoint.Authorizer[*Input]); ok {
		validators = bindAuthorizer(validators, func(ctx context.Context, input any) error {
			return authz.Authorize(ctx, input.(*Input))
		})
	}
	RegisterOperation(api, operation(method, path, c.Spec(), opts...), validators, c.Handle)
}

// AuthorizeHook marks where a controller's Authorize method runs in a Validators slice.
// Controllers that do not implement endpoint.Authorizer treat it as a no-op.
func AuthorizeHook(context.Context, any) error { return nil }

var authorizeHookPtr = reflect.ValueOf(AuthorizeHook).Pointer()

func bindAuthorizer(validators Validators, authz ValidateFunc) Validators {
	out := slices.Clone(validators)
	for i, v := range out {
		if v != nil && reflect.ValueOf(v).Pointer() == authorizeHookPtr {
			out[i] = authz
			return out
		}
	}
	return append(Validators{authz}, out...)
}

// Get registers a GET controller.
func Get[Input, Output any](api *API, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	register(api, http.MethodGet, path, c, opts...)
}

// Post registers a POST controller.
func Post[Input, Output any](api *API, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	register(api, http.MethodPost, path, c, opts...)
}

// Put registers a PUT controller.
func Put[Input, Output any](api *API, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	register(api, http.MethodPut, path, c, opts...)
}

// Patch registers a PATCH controller.
func Patch[Input, Output any](api *API, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
	register(api, http.MethodPatch, path, c, opts...)
}

// Delete registers a DELETE controller.
func Delete[Input, Output any](api *API, path string, c endpoint.Controller[*Input, *Output], opts ...Option) {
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
