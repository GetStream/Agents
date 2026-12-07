package routing

import (
	"context"
	"maps"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
)

// OpaqueInput and OpaqueOutput are placeholder types used by HTTP and
// LegacyHumaController adapters so they satisfy endpoint.Controller and pass
// directly into Router.Get, Post, Put, Patch, Delete, Options, Match, and Any.
type (
	OpaqueInput  struct{}
	OpaqueOutput struct{}
)

// Handler is a type-erased controller accepted by every Router verb method.
// HTTP, HTTPHandler, and LegacyHumaController all return Handler so route
// packages can hold controllers on dependency structs without naming
// package-private request or response types.
type Handler = endpoint.Controller[*OpaqueInput, *OpaqueOutput]

type rawHTTPTarget interface {
	httpHandler() http.Handler
}

type legacyHumaTarget interface {
	legacyOperationID() string
	mountLegacyHuma(api *humabind.API, method, path string, opts ...humabind.Option)
}

type httpController struct {
	handler http.Handler
}

func (httpController) Spec() endpoint.Spec { return endpoint.Spec{} }
func (httpController) Handle(context.Context, *OpaqueInput) (*OpaqueOutput, error) {
	return nil, nil
}
func (c httpController) httpHandler() http.Handler { return c.handler }

// HTTP adapts a net/http.HandlerFunc so it can be passed directly to
// route.Get, route.Post, route.Put, route.Patch, route.Delete, route.Options,
// route.Match, or route.Any.
//
// Routes registered with HTTP mount directly onto the underlying chi.Mux
// without Huma JSON decoding overhead, while still inheriting group prefixes,
// middleware, exclusions, and route names.
func HTTP(fn http.HandlerFunc) Handler {
	if fn == nil {
		return nil
	}
	return httpController{handler: fn}
}

// HTTPHandler adapts a net/http.Handler so it can be passed directly to any
// Router verb method.
func HTTPHandler(h http.Handler) Handler {
	if h == nil {
		return nil
	}
	return httpController{handler: h}
}

type legacyHumaController struct {
	operationID string
	mount       func(api *humabind.API, method, path string, opts ...humabind.Option)
}

func (c legacyHumaController) Spec() endpoint.Spec { return endpoint.Spec{Name: c.operationID} }
func (legacyHumaController) Handle(context.Context, *OpaqueInput) (*OpaqueOutput, error) {
	return nil, nil
}
func (c legacyHumaController) legacyOperationID() string { return c.operationID }
func (c legacyHumaController) mountLegacyHuma(api *humabind.API, method, path string, opts ...humabind.Option) {
	c.mount(api, method, path, opts...)
}

// LegacyHumaController adapts a legacy (huma.Operation, handler) pair so it
// can be passed directly to route.Get, route.Post, etc.
//
// The method and path passed to route.<Method>(uri, ...) take precedence over
// op.Method and op.Path so route files stay the single source of truth.
//
// Named explicitly so call sites stand out as migration targets to be
// refactored into transport-free endpoint.Controller implementations.
func LegacyHumaController[Input, Output any](
	op huma.Operation,
	fn func(context.Context, *Input) (*Output, error),
) Handler {
	if fn == nil {
		return nil
	}
	return legacyHumaController{
		operationID: op.OperationID,
		mount: func(api *humabind.API, method, path string, opts ...humabind.Option) {
			copied := op
			copied.Method = method
			copied.Path = path
			if copied.Responses != nil {
				copied.Responses = maps.Clone(copied.Responses)
			}
			for _, opt := range opts {
				if opt != nil {
					opt(&copied)
				}
			}
			humabind.Register(api, copied, fn)
		},
	}
}
