package aku

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"sync"

	"github.com/go-playground/validator/v10"
	"github.com/nijaru/aku/internal/bind"
	"github.com/nijaru/aku/internal/contract"
	"github.com/nijaru/aku/internal/render"
	"github.com/nijaru/aku/problem"
)

// Handler is the canonical typed handler signature.
type Handler[In any, Out any] func(context.Context, In) (Out, error)

// Router is the interface implemented by App and Group for route registration.
type Router interface {
	Handle(method, pattern string, handler http.Handler, route *Route) error
	HandleHTTP(method, pattern string, handler http.Handler, opts ...RouteOption) error
	Metrics(pattern string, handler http.Handler, opts ...RouteOption) error
	App() *App
	Prefix() string
	Middleware() []func(http.Handler) http.Handler
	Static(prefix, root string, opts ...RouteOption) error
	StaticFS(prefix string, fs http.FileSystem, opts ...RouteOption) error
}

func wrapHandler(handler http.Handler, middleware []func(http.Handler) http.Handler) http.Handler {
	finalHandler := handler
	for i := len(middleware) - 1; i >= 0; i-- {
		finalHandler = middleware[i](finalHandler)
	}
	return finalHandler
}

// Get registers a new GET route on the router.
func Get[In any, Out any](
	r Router,
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) error {
	return register(r, http.MethodGet, pattern, handler, opts...)
}

// Post registers a new POST route on the router.
func Post[In any, Out any](
	r Router,
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) error {
	return register(r, http.MethodPost, pattern, handler, opts...)
}

// Put registers a new PUT route on the router.
func Put[In any, Out any](
	r Router,
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) error {
	return register(r, http.MethodPut, pattern, handler, opts...)
}

// Patch registers a new PATCH route on the router.
func Patch[In any, Out any](
	r Router,
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) error {
	return register(r, http.MethodPatch, pattern, handler, opts...)
}

// Delete registers a new DELETE route on the router.
func Delete[In any, Out any](
	r Router,
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) error {
	return register(r, http.MethodDelete, pattern, handler, opts...)
}

// Options registers a new OPTIONS route on the router.
func Options[In any, Out any](
	r Router,
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) error {
	return register(r, http.MethodOptions, pattern, handler, opts...)
}

// register registers a new route with the router.
func register[In any, Out any](
	r Router,
	method, pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) error {
	app := r.App()
	meta := defaultRouteMeta()
	if handler == nil {
		return errors.New("handler must not be nil")
	}
	if err := bind.Validate[In](); err != nil {
		return err
	}

	for _, opt := range opts {
		opt(&meta)
	}
	if meta.openapiError != nil {
		return meta.openapiError
	}
	requestMediaTypes, err := normalizeMediaTypes(meta.requestMediaTypes)
	if err != nil {
		return err
	}
	responseMediaType, err := normalizeMediaType(meta.responseMediaType)
	if err != nil {
		return err
	}
	if meta.openapi != nil && len(meta.openapi.Responses) == 0 {
		return errors.New("OpenAPI operation must define at least one response")
	}

	// Compile the extractor and schema once at startup.
	extractor, schema := bind.CompilerWithJSONMediaTypes[In](requestMediaTypes)
	meta.schema = schema

	// Extract custom messages from the input struct (Query, Path, Body, etc.)
	customMessages := bind.GetCustomMessages(reflect.TypeFor[In]())

	// Compile the response plan once at startup. Plain outputs remain JSON;
	// tagged output structs opt into explicit HTTP metadata.
	responsePlan, err := compileResponse[Out](meta.status, responseMediaType)
	if err != nil {
		return err
	}
	outType := reflect.TypeFor[Out]()
	bindConfig := app.bindConfigSnapshot()

	// Type to cache the reflect.Value and pointer together.
	type PooledIn struct {
		ptr *In
		val reflect.Value
	}

	// Pool for input structs to minimize allocations.
	pool := sync.Pool{
		New: func() any {
			ptr := new(In)
			return &PooledIn{
				ptr: ptr,
				val: reflect.ValueOf(ptr).Elem(),
			}
		},
	}

	// Define the wrapper handler.
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pooled := pool.Get().(*PooledIn)
		in := pooled.ptr
		defer func() {
			// Zero out the struct before putting it back.
			var zero In
			*in = zero
			pool.Put(pooled)
		}()

		// 1. Extract and bind parameters.
		if err := extractor(r.Context(), r, in, pooled.val, &bindConfig); err != nil {
			if bindErr, ok := errors.AsType[*bind.BindError](err); ok {
				if bindErr.Source == "body" &&
					errors.Is(bindErr.Err, bind.ErrUnsupportedMediaType) {
					handleError(app, w, r, problem.Problemf(
						http.StatusUnsupportedMediaType,
						"Unsupported Media Type",
						"request body must use application/json, a +json media type, or a declared JSON media type",
					))
				} else if bindErr.Source == "auth" {
					if bindErr.Challenge != "" {
						w.Header().Set("WWW-Authenticate", bindErr.Challenge)
					}
					handleError(app, w, r, problem.Unauthorized(bindErr.Err.Error()))
				} else if _, ok := errors.AsType[*http.MaxBytesError](
					bindErr.Err,
				); ok {
					handleError(app, w, r, bindErr.Err)
				} else {
					handleError(
						app,
						w,
						r,
						problem.ValidationProblem(
							"Request extraction or validation failed",
							[]problem.InvalidParam{
								{
									Name:   bindErr.Field,
									In:     bindErr.Source,
									Reason: bindErr.Err.Error(),
								},
							},
						),
					)
				}
			} else {
				if prob, ok := errors.AsType[*problem.Details](err); ok {
					handleError(app, w, r, prob)
				} else {
					handleError(app, w, r, problem.BadRequest(err.Error()))
				}
			}
			return
		}

		// 2. Run validator if present.
		if app.validator != nil {
			if err := app.validator.Struct(in); err != nil {
				if vErr, ok := errors.AsType[validator.ValidationErrors](err); ok {
					handleError(
						app,
						w,
						r,
						problem.ValidationProblem(
							"Input validation failed",
							problem.FromValidationErrors(vErr, customMessages),
						),
					)
				} else {
					handleError(app, w, r, problem.BadRequest(err.Error()))
				}
				return
			}
		}

		// 3. Call the user handler.
		out, err := handler(r.Context(), *in)
		if err != nil {
			handleError(app, w, r, err)
			return
		}

		// 4. Render the compiled success response.
		if err := responsePlan.write(w, r, out); err != nil {
			handleResponseWriteError(app, w, r, err)
		}
	})

	// Apply route-local middleware, then group middleware.
	finalHandler := wrapHandler(h, meta.middleware)
	groupMW := r.Middleware()
	finalHandler = wrapHandler(finalHandler, groupMW)

	fullPattern := r.Prefix() + pattern
	route := &Route{
		Method:      method,
		Pattern:     fullPattern,
		Status:      meta.status,
		Summary:     meta.summary,
		Description: meta.description,
		OperationID: meta.operationID,
		Deprecated:  meta.deprecated,
		Internal:    meta.internal,
		Tags:        meta.tags,
		Security:    meta.security,
		Schema:      schema,
		OutputType:  outType,
		middleware: append(
			slices.Clone(groupMW),
			meta.middleware...,
		),
		operation: &contract.Operation{
			Method:      method,
			Pattern:     fullPattern,
			Status:      meta.status,
			Summary:     meta.summary,
			Description: meta.description,
			OperationID: meta.operationID,
			Deprecated:  meta.deprecated,
			Internal:    meta.internal,
			Tags:        slices.Clone(meta.tags),
			Security:    cloneSecurity(meta.security),
			Request:     schema,
			Response:    responsePlan.descriptor(),
		},
		openapi:        cloneOpenAPIOperation(meta.openapi),
		openapiPatches: cloneOpenAPIOperationPatches(meta.openapiPatches),
	}
	if err := bind.ValidatePathPattern(fullPattern, schema); err != nil {
		return err
	}

	// Register with the router.
	if err := registerRoute(r, method, pattern, finalHandler, route); err != nil {
		return err
	}
	registerAuthSecurity(app, route, schema.Auth)

	return nil
}

func registerRoute(
	r Router,
	method, pattern string,
	handler http.Handler,
	route *Route,
) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("register %s route %q: %v", method, pattern, recovered)
		}
	}()
	return r.Handle(method, pattern, handler, route)
}

func registerAuthSecurity(app *App, route *Route, auths []bind.AuthScheme) {
	if len(auths) == 0 {
		return
	}

	app.mu.Lock()
	defer app.mu.Unlock()
	required := make(map[string][]string)
	for _, auth := range auths {
		app.securitySchemes[auth.Name] = SecurityScheme{
			Type:         auth.Type,
			Description:  auth.Description,
			Scheme:       auth.Scheme,
			BearerFormat: auth.BearerFmt,
			In:           auth.In,
			Name:         auth.ParamName,
		}
		if auth.Required {
			required[auth.Name] = []string{}
		}
	}

	// Multiple required credentials are an AND relationship in OpenAPI, so
	// represent them in one security requirement object. Explicit route
	// security options remain authoritative.
	if len(route.Security) == 0 && len(required) > 0 {
		route.Security = []map[string][]string{required}
	}
	if route.operation != nil {
		route.operation.Security = cloneSecurity(route.Security)
	}
	app.openapiVersion++
}

func handleError(app *App, w http.ResponseWriter, r *http.Request, err error) {
	app.mu.RLock()
	errorHandler := app.errorHandler
	app.mu.RUnlock()

	app.observeError(r.Context(), err)

	if errorHandler != nil {
		errorHandler(w, r, err)
		return
	}

	if prob, ok := errors.AsType[*problem.Details](err); ok {
		render.Problem(w, prob.Status, prob)
	} else if maxBytesErr, ok := errors.AsType[*http.MaxBytesError](err); ok {
		render.Problem(
			w,
			http.StatusRequestEntityTooLarge,
			problem.PayloadTooLarge(
				"request body exceeds maximum allowed size of "+humanBytes(maxBytesErr.Limit),
			),
		)
	} else {
		// Default behavior for non-Problem errors
		render.Problem(
			w,
			http.StatusInternalServerError,
			problem.InternalServerError("internal server error"),
		)
	}
}

func humanBytes(b int64) string {
	const (
		kb = 1024
		mb = kb * 1024
		gb = mb * 1024
	)
	switch {
	case b >= gb:
		return formatBytes(b, gb, "GB")
	case b >= mb:
		return formatBytes(b, mb, "MB")
	case b >= kb:
		return formatBytes(b, kb, "KB")
	default:
		return strconv.FormatInt(b, 10) + " B"
	}
}

func formatBytes(n, unit int64, suffix string) string {
	if n%unit == 0 {
		return strconv.FormatInt(n/unit, 10) + " " + suffix
	}
	quo := n / unit
	rem := (n % unit * 10) / unit
	return strconv.FormatInt(quo, 10) + "." + strconv.FormatInt(rem, 10) + " " + suffix
}

func streamResponse(out any) (Stream, bool) {
	switch s := out.(type) {
	case Stream:
		return s, true
	case *Stream:
		if s == nil {
			return Stream{}, false
		}
		return *s, true
	default:
		return Stream{}, false
	}
}

func sseResponse(out any) (SSE, bool) {
	switch s := out.(type) {
	case SSE:
		return s, true
	case *SSE:
		if s == nil {
			return SSE{}, false
		}
		return *s, true
	default:
		return SSE{}, false
	}
}

func isNilReader(reader io.Reader) bool {
	if reader == nil {
		return true
	}
	value := reflect.ValueOf(reader)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
