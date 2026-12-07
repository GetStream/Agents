package routing

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
)

// allMethods is the set of HTTP methods registered by Router.Any.
var allMethods = []string{
	http.MethodGet,
	http.MethodHead,
	http.MethodPost,
	http.MethodPut,
	http.MethodPatch,
	http.MethodDelete,
	http.MethodOptions,
}

// Option configures a root Router created by New.
type Option func(*routerCore)

// WithMux attaches an existing *chi.Mux to the Router instead of creating a new one.
func WithMux(mux *chi.Mux) Option {
	return func(c *routerCore) {
		if mux != nil {
			c.mux = mux
		}
	}
}

// WithOpenAPI enables Huma/OpenAPI registration on the Router using cfg and
// optional request validators.
func WithOpenAPI(cfg huma.Config, validators ...humabind.ValidateFunc) Option {
	return func(c *routerCore) {
		c.openAPIConfig = &cfg
		c.openAPIValidators = slices.Clone(validators)
	}
}

// WithAPI attaches a pre-built *humabind.API to the Router.
func WithAPI(api *humabind.API) Option {
	return func(c *routerCore) {
		c.api = api
	}
}

// WithOperationNamer sets a callback invoked before a named raw HTTP route's
// handler runs, allowing request logs to record the matched operation_type.
func WithOperationNamer(fn func(ctx context.Context, name string)) Option {
	return func(c *routerCore) {
		c.nameOperation = fn
	}
}

// WithNotFound configures the 404 handler on the Router's chi.Mux.
func WithNotFound(fn http.HandlerFunc) Option {
	return func(c *routerCore) {
		c.notFound = fn
	}
}

// WithMethodNotAllowed configures the 405 handler on the Router's chi.Mux.
func WithMethodNotAllowed(fn http.HandlerFunc) Option {
	return func(c *routerCore) {
		c.methodNotAllowed = fn
	}
}

// WithPostMount registers a hook invoked once right after Mount commits all
// routes onto the underlying chi.Mux and *humabind.API.
func WithPostMount(fn func(*Router)) Option {
	return func(c *routerCore) {
		if fn != nil {
			c.postMount = append(c.postMount, fn)
		}
	}
}

// Info describes one registered route for inspection (similar to route:list).
type Info struct {
	Method     string
	Path       string
	Name       string
	Middleware []string
	Huma       bool
}

type routerCore struct {
	mux               *chi.Mux
	api               *humabind.API
	openAPIConfig     *huma.Config
	openAPIValidators []humabind.ValidateFunc
	nameOperation     func(ctx context.Context, name string)
	notFound          http.HandlerFunc
	methodNotAllowed  http.HandlerFunc
	postMount         []func(*Router)
	routes            []*Route
	legacyHumaRoutes  []Info
	mounted           bool
}

// Router registers typed controllers, raw net/http handlers (via routing.HTTP),
// and legacy Huma operations (via routing.LegacyHumaController) through one
// unified verb API, and binds them onto one or more *http.Server instances.
//
// Builder methods (Prefix, Middleware, Without, Name, With) return a new derived
// Router without modifying the receiver, so groups never leak settings into
// sibling routes.
type Router struct {
	core        *routerCore
	prefix      string
	namePrefix  string
	middlewares []Middleware
	excluded    map[any]struct{}
	validators  humabind.Validators
}

// New creates a root Router. By default it allocates a fresh *chi.Mux; pass
// WithOpenAPI or WithAPI to enable Huma controllers and OpenAPI generation.
func New(opts ...Option) *Router {
	core := &routerCore{}
	for _, opt := range opts {
		if opt != nil {
			opt(core)
		}
	}
	if core.mux == nil {
		core.mux = chi.NewRouter()
	}
	if core.notFound != nil {
		core.mux.NotFound(core.notFound)
	}
	if core.methodNotAllowed != nil {
		core.mux.MethodNotAllowed(core.methodNotAllowed)
	}
	if core.api == nil && core.openAPIConfig != nil {
		core.api = humabind.New(humachi.New(core.mux, *core.openAPIConfig), core.openAPIValidators...)
	}
	return &Router{core: core}
}

// Mux returns the Router's underlying *chi.Mux.
func (r *Router) Mux() *chi.Mux {
	return r.core.mux
}

// HumaAPI returns the Router's underlying *humabind.API, or nil when OpenAPI is
// not enabled on this Router.
func (r *Router) HumaAPI() *humabind.API {
	return r.core.api
}

func (r *Router) clone() *Router {
	cp := &Router{
		core:        r.core,
		prefix:      r.prefix,
		namePrefix:  r.namePrefix,
		middlewares: slices.Clone(r.middlewares),
		validators:  slices.Clone(r.validators),
	}
	if len(r.excluded) > 0 {
		cp.excluded = make(map[any]struct{}, len(r.excluded))
		maps.Copy(cp.excluded, r.excluded)
	}
	return cp
}

// Prefix returns a derived Router that prepends prefix to every route registered on it.
func (r *Router) Prefix(prefix string) *Router {
	cp := r.clone()
	cp.prefix = joinPath(r.prefix, prefix)
	return cp
}

// Name returns a derived Router that prepends prefix to the name of every route
// registered on it.
func (r *Router) Name(prefix string) *Router {
	cp := r.clone()
	cp.namePrefix = r.namePrefix + prefix
	return cp
}

// Middleware returns a derived Router that runs mw (in order) around every route
// registered on it, after any middleware inherited from parent groups.
func (r *Router) Middleware(mw ...Middleware) *Router {
	cp := r.clone()
	for _, m := range mw {
		if m == nil {
			continue
		}
		if cp.excluded != nil {
			delete(cp.excluded, middlewareKey(m))
		}
		cp.middlewares = append(cp.middlewares, m)
	}
	return cp
}

// Without returns a derived Router that skips the given middlewares on every
// route registered on it.
func (r *Router) Without(mw ...Middleware) *Router {
	cp := r.clone()
	if cp.excluded == nil {
		cp.excluded = make(map[any]struct{}, len(mw))
	}
	for _, m := range mw {
		if key := middlewareKey(m); key != nil {
			cp.excluded[key] = struct{}{}
		}
	}
	return cp
}

// With returns a derived Router whose Huma operations also run validators after
// any validators already attached to the parent router.
func (r *Router) With(validators ...humabind.ValidateFunc) *Router {
	cp := r.clone()
	cp.validators = append(cp.validators, validators...)
	return cp
}

// Group invokes fn with this Router so grouped routes can be indented under
// their shared Prefix, Middleware, Name, or With settings.
func (r *Router) Group(fn func(route *Router)) {
	if fn != nil {
		fn(r)
	}
}

// effectiveMiddlewares returns the router's middleware stack with exclusions removed.
func (r *Router) effectiveMiddlewares(extra []Middleware, routeExcluded map[any]struct{}) []Middleware {
	out := make([]Middleware, 0, len(r.middlewares)+len(extra))
	for _, m := range r.middlewares {
		key := middlewareKey(m)
		if _, skip := r.excluded[key]; skip {
			continue
		}
		if _, skip := routeExcluded[key]; skip {
			continue
		}
		out = append(out, m)
	}
	for _, m := range extra {
		if m == nil {
			continue
		}
		key := middlewareKey(m)
		if _, skip := routeExcluded[key]; skip {
			continue
		}
		out = append(out, m)
	}
	return out
}

// Route represents one or more HTTP method bindings returned by Get, Post, Put,
// Patch, Delete, Options, Match, or Any. Chain Name, Middleware, or Without onto
// it before calling Router.Mount, Router.Handler, Router.Bind, or Router.OpenAPI.
type Route struct {
	router      *Router
	methods     []string
	path        string
	httpHandler http.Handler
	mountHuma   func(api *humabind.API, method, path string, extraOpts ...humabind.Option)
	huma        bool
	defaultName string
	name        string
	middlewares []Middleware
	excluded    map[any]struct{}
}

// Name sets the route's name (prepended with any group Name prefix).
// For raw HTTP routes, when WithOperationNamer is configured, the name is also
// recorded as the request's operation_type. For Huma routes, it overrides the
// operation's OperationID.
func (rt *Route) Name(name string) *Route {
	if rt == nil {
		return nil
	}
	if rt.router != nil {
		rt.name = rt.router.namePrefix + name
	} else {
		rt.name = name
	}
	return rt
}

// Middleware appends middleware that runs on this route after its group's middleware.
func (rt *Route) Middleware(mw ...Middleware) *Route {
	if rt == nil {
		return nil
	}
	for _, m := range mw {
		if m == nil {
			continue
		}
		if rt.excluded != nil {
			delete(rt.excluded, middlewareKey(m))
		}
		rt.middlewares = append(rt.middlewares, m)
	}
	return rt
}

// Without excludes one or more inherited middlewares from running on this route.
func (rt *Route) Without(mw ...Middleware) *Route {
	if rt == nil {
		return nil
	}
	if rt.excluded == nil {
		rt.excluded = make(map[any]struct{}, len(mw))
	}
	for _, m := range mw {
		if key := middlewareKey(m); key != nil {
			rt.excluded[key] = struct{}{}
		}
	}
	return rt
}

func (r *Router) addRoute[Input, Output any](
	methods []string,
	uri string,
	c endpoint.Controller[*Input, *Output],
	opts ...humabind.Option,
) *Route {
	if any(c) == nil {
		return &Route{router: r}
	}
	path := joinPath(r.prefix, uri)

	if raw, ok := any(c).(rawHTTPTarget); ok {
		h := raw.httpHandler()
		if h == nil {
			return &Route{router: r}
		}
		rt := &Route{
			router:      r,
			methods:     slices.Clone(methods),
			path:        path,
			httpHandler: h,
		}
		r.core.routes = append(r.core.routes, rt)
		return rt
	}

	if legacy, ok := any(c).(legacyHumaTarget); ok {
		baseOpts := slices.Clone(opts)
		rt := &Route{
			router:      r,
			methods:     slices.Clone(methods),
			path:        path,
			huma:        true,
			defaultName: legacy.legacyOperationID(),
			mountHuma: func(api *humabind.API, method, fullPath string, extraOpts ...humabind.Option) {
				all := make([]humabind.Option, 0, len(baseOpts)+len(extraOpts))
				all = append(all, baseOpts...)
				all = append(all, extraOpts...)
				legacy.mountLegacyHuma(api, method, fullPath, all...)
			},
		}
		r.core.routes = append(r.core.routes, rt)
		return rt
	}

	baseOpts := slices.Clone(opts)
	rt := &Route{
		router:      r,
		methods:     slices.Clone(methods),
		path:        path,
		huma:        true,
		defaultName: c.Spec().Name,
		mountHuma: func(api *humabind.API, method, fullPath string, extraOpts ...humabind.Option) {
			all := make([]humabind.Option, 0, len(baseOpts)+len(extraOpts))
			all = append(all, baseOpts...)
			all = append(all, extraOpts...)
			humabind.RegisterController(api, method, fullPath, c, all...)
		},
	}
	r.core.routes = append(r.core.routes, rt)
	return rt
}

// Get registers a GET route for a typed endpoint.Controller, a raw HTTP handler
// (via routing.HTTP), or a legacy Huma operation (via routing.LegacyHumaController).
func (r *Router) Get[Input, Output any](uri string, c endpoint.Controller[*Input, *Output], opts ...humabind.Option) *Route {
	return r.addRoute([]string{http.MethodGet}, uri, c, opts...)
}

// Post registers a POST route.
func (r *Router) Post[Input, Output any](uri string, c endpoint.Controller[*Input, *Output], opts ...humabind.Option) *Route {
	return r.addRoute([]string{http.MethodPost}, uri, c, opts...)
}

// Put registers a PUT route.
func (r *Router) Put[Input, Output any](uri string, c endpoint.Controller[*Input, *Output], opts ...humabind.Option) *Route {
	return r.addRoute([]string{http.MethodPut}, uri, c, opts...)
}

// Patch registers a PATCH route.
func (r *Router) Patch[Input, Output any](uri string, c endpoint.Controller[*Input, *Output], opts ...humabind.Option) *Route {
	return r.addRoute([]string{http.MethodPatch}, uri, c, opts...)
}

// Delete registers a DELETE route.
func (r *Router) Delete[Input, Output any](uri string, c endpoint.Controller[*Input, *Output], opts ...humabind.Option) *Route {
	return r.addRoute([]string{http.MethodDelete}, uri, c, opts...)
}

// Options registers an OPTIONS route.
func (r *Router) Options[Input, Output any](uri string, c endpoint.Controller[*Input, *Output], opts ...humabind.Option) *Route {
	return r.addRoute([]string{http.MethodOptions}, uri, c, opts...)
}

// Match registers a route that answers each HTTP method in methods.
func (r *Router) Match[Input, Output any](methods []string, uri string, c endpoint.Controller[*Input, *Output], opts ...humabind.Option) *Route {
	return r.addRoute(methods, uri, c, opts...)
}

// Any registers a route that answers every standard HTTP method.
func (r *Router) Any[Input, Output any](uri string, c endpoint.Controller[*Input, *Output], opts ...humabind.Option) *Route {
	return r.addRoute(allMethods, uri, c, opts...)
}

// LegacyAPI returns a *humabind.API scoped to this Router's prefix, middleware
// stack, and validators for bulk legacy register*(api) functions awaiting
// refactoring to endpoint.Controller or LegacyHumaController.
func (r *Router) LegacyAPI() *humabind.API {
	if r.core.api == nil {
		return nil
	}
	grp := huma.NewGroup(r.core.api.API)
	mws := r.effectiveMiddlewares(nil, nil)
	mwNames := make([]string, 0, len(mws))
	for _, mw := range mws {
		grp.UseMiddleware(toHumaMiddleware(mw))
		if name := middlewareName(mw); name != "" {
			mwNames = append(mwNames, name)
		}
	}
	prefix := r.prefix
	seen := map[string]struct{}{}
	grp.UseModifier(func(o *huma.Operation, next func(*huma.Operation)) {
		modified := *o
		if prefix != "" {
			modified.Path = joinPath(prefix, modified.Path)
		}
		key := modified.Method + " " + modified.Path
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			r.core.legacyHumaRoutes = append(r.core.legacyHumaRoutes, Info{
				Method:     modified.Method,
				Path:       modified.Path,
				Name:       modified.OperationID,
				Middleware: slices.Clone(mwNames),
				Huma:       true,
			})
		}
		next(&modified)
	})
	return r.core.api.WithAPI(grp).With(r.validators...)
}

// Mount commits every HTTP and Huma route registered on r (and its derived
// groups) onto the underlying chi.Mux and *humabind.API, then runs any
// WithPostMount hooks. Calling Mount more than once is a no-op.
func (r *Router) Mount() {
	if r.core.mounted {
		return
	}
	r.core.mounted = true

	for _, rt := range r.core.routes {
		mws := rt.router.effectiveMiddlewares(rt.middlewares, rt.excluded)
		if rt.huma {
			if r.core.api == nil || rt.mountHuma == nil {
				continue
			}
			grp := huma.NewGroup(r.core.api.API)
			for _, mw := range mws {
				grp.UseMiddleware(toHumaMiddleware(mw))
			}
			api := r.core.api.WithAPI(grp).With(rt.router.validators...)
			var extraOpts []humabind.Option
			if rt.name != "" {
				name := rt.name
				extraOpts = append(extraOpts, func(o *huma.Operation) {
					o.OperationID = name
				})
			}
			for _, method := range rt.methods {
				rt.mountHuma(api, method, rt.path, extraOpts...)
			}
			continue
		}

		if r.core.mux == nil || rt.httpHandler == nil {
			continue
		}
		handler := rt.httpHandler
		if rt.name != "" && r.core.nameOperation != nil {
			name := rt.name
			inner := handler
			namer := r.core.nameOperation
			handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				namer(req.Context(), name)
				inner.ServeHTTP(w, req)
			})
		}
		for i := len(mws) - 1; i >= 0; i-- {
			handler = mws[i].Handle(handler)
		}
		for _, method := range rt.methods {
			r.core.mux.Method(method, rt.path, handler)
		}
	}

	for _, hook := range r.core.postMount {
		hook(r)
	}
}

// Handler mounts all routes (if not already mounted), wraps the underlying
// chi.Mux in wrap (first wrapper innermost, last wrapper outermost), and
// returns the resulting http.Handler.
func (r *Router) Handler(wrap ...func(http.Handler) http.Handler) http.Handler {
	r.Mount()
	var h http.Handler = r.core.mux
	for _, w := range wrap {
		if w != nil {
			h = w(h)
		}
	}
	return h
}

// Bind mounts all routes (if not already mounted), applies wrap, and assigns
// the resulting http.Handler to srv.Handler.
func (r *Router) Bind(srv *http.Server, wrap ...func(http.Handler) http.Handler) {
	if srv == nil {
		return
	}
	srv.Handler = r.Handler(wrap...)
}

// OpenAPI mounts all routes (if not already mounted) and returns the Router's
// OpenAPI document, or nil when OpenAPI is not enabled.
func (r *Router) OpenAPI() *huma.OpenAPI {
	r.Mount()
	if r.core.api == nil {
		return nil
	}
	return r.core.api.OpenAPI()
}

// OperationNames returns a map of "METHOD /pattern" -> route name for all named
// raw HTTP routes registered on r. This lets request logging report
// operation_type even when auth middleware rejects a request before the handler
// runs.
func (r *Router) OperationNames() map[string]string {
	out := make(map[string]string)
	for _, rt := range r.core.routes {
		if rt.huma || rt.name == "" {
			continue
		}
		for _, method := range rt.methods {
			out[method+" "+rt.path] = rt.name
		}
	}
	return out
}

// Routes returns metadata for every HTTP and Huma route registered on r.
func (r *Router) Routes() []Info {
	out := make([]Info, 0, len(r.core.routes)+len(r.core.legacyHumaRoutes))
	for _, rt := range r.core.routes {
		mws := rt.router.effectiveMiddlewares(rt.middlewares, rt.excluded)
		mwNames := make([]string, 0, len(mws))
		for _, mw := range mws {
			if name := middlewareName(mw); name != "" {
				mwNames = append(mwNames, name)
			}
		}
		name := rt.name
		if name == "" {
			name = rt.defaultName
		}
		for _, method := range rt.methods {
			out = append(out, Info{
				Method:     method,
				Path:       rt.path,
				Name:       name,
				Middleware: mwNames,
				Huma:       rt.huma,
			})
		}
	}
	out = append(out, r.core.legacyHumaRoutes...)
	return out
}

// joinPath joins a group prefix and route URI without introducing double or
// trailing slashes.
func joinPath(prefix, uri string) string {
	p := strings.TrimRight(prefix, "/")
	if uri == "" || uri == "/" {
		if p == "" {
			return "/"
		}
		return p
	}
	if !strings.HasPrefix(uri, "/") {
		uri = "/" + uri
	}
	return p + uri
}
