// Package routing provides a composable HTTP and Huma router with immutable
// groups, path prefixes, named routes, and middleware chains.
package routing

import (
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
)

// Middleware wraps HTTP requests for a route or group.
//
// Define middleware as a struct type when you want routes or subgroups to be
// able to exclude it with Without(MyMiddleware{}). Use MiddlewareFunc for
// inline or one-off HTTP middleware.
type Middleware interface {
	Handle(next http.Handler) http.Handler
}

// HumaMiddleware is an optional interface a Middleware may also implement when
// it needs access to the matched Huma operation (for example, enforcing
// x-client-accessible or recording operation names). HumaMiddleware is called
// once when the route group is built, avoiding per-request wrapper allocations.
//
// Any Middleware that does not implement HumaMiddleware is automatically
// adapted to run on Huma routes via humachi.
type HumaMiddleware interface {
	HumaMiddleware() func(ctx huma.Context, next func(huma.Context))
}

// MiddlewareFunc adapts a plain net/http middleware function into a Middleware.
type MiddlewareFunc func(next http.Handler) http.Handler

// Handle applies f to next.
func (f MiddlewareFunc) Handle(next http.Handler) http.Handler {
	if f == nil {
		return next
	}
	return f(next)
}

// HumaMiddlewareFunc adapts a plain Huma middleware function into a Middleware.
// It is a no-op on raw HTTP routes and runs on Huma routes.
type HumaMiddlewareFunc func(ctx huma.Context, next func(huma.Context))

// Handle is a no-op for raw HTTP routes.
func (f HumaMiddlewareFunc) Handle(next http.Handler) http.Handler { return next }

// HumaMiddleware returns f for Huma routes.
func (f HumaMiddlewareFunc) HumaMiddleware() func(ctx huma.Context, next func(huma.Context)) {
	if f == nil {
		return func(ctx huma.Context, next func(huma.Context)) { next(ctx) }
	}
	return f
}

// middlewareKey identifies mw for Without() matching.
// Struct types match by concrete type so Without(auth.ServerOnly{}) excludes
// auth.ServerOnly{Auth: appAuth} regardless of field values.
func middlewareKey(mw Middleware) any {
	if mw == nil {
		return nil
	}
	t := reflect.TypeOf(mw)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Func {
		return reflect.ValueOf(mw).Pointer()
	}
	return t
}

// middlewareName returns a readable name for mw used by Router.Routes().
func middlewareName(mw Middleware) string {
	if mw == nil {
		return ""
	}
	t := reflect.TypeOf(mw)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Name() != "" {
		if pkg := t.PkgPath(); pkg != "" {
			// Use only the last package segment so names read as "auth.RequireApp".
			for i := len(pkg) - 1; i >= 0; i-- {
				if pkg[i] == '/' {
					return pkg[i+1:] + "." + t.Name()
				}
			}
			return pkg + "." + t.Name()
		}
		return t.Name()
	}
	return t.String()
}

// toHumaMiddleware turns any Middleware into a Huma middleware function.
func toHumaMiddleware(mw Middleware) func(ctx huma.Context, next func(huma.Context)) {
	if hm, ok := mw.(HumaMiddleware); ok {
		return hm.HumaMiddleware()
	}
	return func(ctx huma.Context, next func(huma.Context)) {
		r, w := humachi.Unwrap(ctx)
		mw.Handle(http.HandlerFunc(func(w2 http.ResponseWriter, r2 *http.Request) {
			next(humachi.NewContext(ctx.Operation(), r2, w2))
		})).ServeHTTP(w, r)
	}
}
