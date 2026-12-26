// Package aku compiles typed HTTP routes into an immutable http.Handler.
package aku

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/nijaru/aku/internal/bind"
	"github.com/nijaru/aku/internal/contract"
	"github.com/nijaru/aku/problem"
)

// Config sets construction policies. Zero limits select 1 MiB for JSON and
// 32 MiB of multipart memory. A negative MaxBodyBytes disables the JSON limit.
// Callbacks and validators must be safe for concurrent requests.
type Config struct {
	Validator                             Validator
	MaxBodyBytes, MaxMultipartMemory      int64
	StrictJSON, StrictQuery, StrictHeader bool
	MapError                              func(context.Context, error) *problem.Details
	ObserveError                          func(context.Context, error)
	SecuritySchemes                       map[string]SecurityScheme
}

// API is a completed routing table and its description. Construct it with Build.
type API struct {
	mux             *http.ServeMux
	routes          []*Operation
	securitySchemes map[string]SecurityScheme
}

type policy struct {
	validator  Validator
	bindConfig bind.Config
	mapError   func(context.Context, error) *problem.Details
	observe    func(context.Context, error)
}

// Route describes a reusable endpoint or group. Build checks it in context.
type (
	Route struct{ compile func(scope) error }
	scope struct {
		api        *API
		policy     *policy
		prefix     string
		middleware []func(http.Handler) http.Handler
	}
)

// Build compiles every declaration into a private mux. No API is published on error.
func Build(c Config, routes ...Route) (*API, error) {
	if c.MaxBodyBytes == 0 {
		c.MaxBodyBytes = 1 << 20
	}
	if c.MaxMultipartMemory == 0 {
		c.MaxMultipartMemory = 32 << 20
	}
	if c.MaxMultipartMemory < 0 {
		return nil, errors.New("negative multipart memory limit")
	}
	p := &policy{
		validator: c.Validator,
		mapError:  c.MapError,
		observe:   c.ObserveError,
		bindConfig: bind.Config{
			MaxBodyBytes:       c.MaxBodyBytes,
			MaxMultipartMemory: c.MaxMultipartMemory,
			StrictJSON:         c.StrictJSON,
			StrictHeader:       c.StrictHeader,
			StrictQuery:        c.StrictQuery,
		},
	}
	a := &API{mux: http.NewServeMux(), securitySchemes: maps.Clone(c.SecuritySchemes)}
	if err := (scope{api: a, policy: p}).add(routes); err != nil {
		return nil, err
	}
	return a, nil
}

func (s scope) add(routes []Route) error {
	for _, r := range routes {
		if r.compile == nil {
			return errors.New("empty route declaration")
		}
		if err := r.compile(s); err != nil {
			return err
		}
	}
	return nil
}

// Group prefixes the patterns of its children.
func Group(prefix string, routes ...Route) Route {
	routes = slices.Clone(routes)
	return Route{func(s scope) error {
		s.prefix += prefix
		return s.add(routes)
	}}
}

// With wraps each child with an ordinary HTTP middleware, outermost first.
func With(m func(http.Handler) http.Handler, routes ...Route) Route {
	routes = slices.Clone(routes)
	return Route{func(s scope) error {
		if m == nil {
			return errors.New("nil middleware")
		}
		s.middleware = append(slices.Clip(s.middleware), m)
		return s.add(routes)
	}}
}

func (s scope) mount(pattern string, h http.Handler, op *Operation) error {
	h = wrapHandler(h, s.middleware)
	if isNilHandler(h) {
		return fmt.Errorf("nil handler for %s", pattern)
	}
	if err := registerMuxHandler(s.api.mux, pattern, h); err != nil {
		return err
	}
	if op != nil {
		s.api.routes = append(s.api.routes, op)
	}
	return nil
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.mux.ServeHTTP(w, r) }

// Routes returns independent snapshots of documented operations.
func (a *API) Routes() []*Operation {
	out := make([]*Operation, len(a.routes))
	for i, r := range a.routes {
		out[i] = cloneRoute(r)
	}
	return out
}

func registerMuxHandler(mux *http.ServeMux, pattern string, handler http.Handler) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("register pattern %q: %v", pattern, recovered)
		}
	}()
	mux.Handle(pattern, handler)
	return nil
}

func isNilHandler(handler http.Handler) bool {
	if handler == nil {
		return true
	}
	value := reflect.ValueOf(handler)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// Handle declares a standard HTTP handler using a "METHOD /path" pattern.
func Handle(pattern string, h http.Handler, opts ...RouteOption) Route {
	opts = slices.Clone(opts)
	return Route{func(s scope) error {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok || method == "" || path == "" {
			return fmt.Errorf("expected METHOD /path, got %q", pattern)
		}
		return s.raw(method, s.prefix+path, h, opts...)
	}}
}

func (s scope) raw(method, pattern string, handler http.Handler, opts ...RouteOption) error {
	if isNilHandler(handler) {
		return errors.New("handler must not be nil")
	}
	meta, err := compileMeta(opts)
	if err != nil {
		return err
	}
	responseMediaType := meta.responseMediaType
	if responseMediaType != "" {
		original := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if w.Header().Get("Content-Type") == "" {
				w.Header().Set("Content-Type", responseMediaType)
			}
			original.ServeHTTP(w, r)
		})
	}
	finalHandler := wrapHandler(handler, meta.middleware)

	route := meta.route(method, pattern, nil, contract.Response{
		Kind: "raw", Status: meta.status, ContentType: responseMediaType,
	})
	return s.mount(method+" "+pattern, finalHandler, route)
}
