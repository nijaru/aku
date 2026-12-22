package aku

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"sync"

	"github.com/go-playground/validator/v10"
	"github.com/nijaru/aku/internal/bind"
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

// requestPlan compiles input extraction once at registration and owns the
// pooled input, bind-config snapshot, and custom validation messages for a
// route. bindAndValidate runs extraction and struct validation before the
// caller invokes its handler; route construction and auth registration stay
// with the caller.
type requestPlan[In any] struct {
	extractor      bind.Extractor[In]
	schema         *bind.Schema
	bindConfig     bind.Config
	customMessages map[string]string
	pool           sync.Pool
}

type pooledRequest[In any] struct {
	ptr *In
	val reflect.Value
}

// requestFailureLabels titles the validation problem for extraction and
// validator failures. HTTP and websocket handshakes word them differently.
type requestFailureLabels struct {
	extraction string
	validation string
}

var (
	httpRequestLabels = requestFailureLabels{
		extraction: "Request extraction or validation failed",
		validation: "Input validation failed",
	}
	websocketHandshakeLabels = requestFailureLabels{
		extraction: "Handshake extraction failed",
		validation: "Handshake validation failed",
	}
)

func newRequestPlan[In any](app *App, mediaTypes []string) *requestPlan[In] {
	extractor, schema := bind.CompilerWithJSONMediaTypes[In](mediaTypes)
	plan := &requestPlan[In]{
		extractor:      extractor,
		schema:         schema,
		bindConfig:     app.bindConfigSnapshot(),
		customMessages: bind.GetCustomMessages(reflect.TypeFor[In]()),
	}
	plan.pool.New = func() any {
		ptr := new(In)
		return &pooledRequest[In]{
			ptr: ptr,
			val: reflect.ValueOf(ptr).Elem(),
		}
	}
	return plan
}

func (p *requestPlan[In]) acquire() *pooledRequest[In] {
	return p.pool.Get().(*pooledRequest[In])
}

func (p *requestPlan[In]) release(pooled *pooledRequest[In]) {
	var zero In
	*pooled.ptr = zero
	p.pool.Put(pooled)
}

// bindAndValidate extracts and validates the request. On failure it writes
// the mapped error response. The handler receives its own input value.
func (p *requestPlan[In]) bindAndValidate(
	app *App,
	w http.ResponseWriter,
	r *http.Request,
	labels requestFailureLabels,
) (in In, ok bool) {
	pooled := p.acquire()
	defer p.release(pooled)
	if err := p.extractor(r.Context(), r, pooled.ptr, pooled.val, &p.bindConfig); err != nil {
		writeBindError(app, w, r, err, labels.extraction)
		return in, false
	}
	if app.validator != nil {
		if err := app.validator.Struct(pooled.ptr); err != nil {
			if vErr, ok := errors.AsType[validator.ValidationErrors](err); ok {
				handleError(
					app, w, r,
					problem.ValidationProblem(
						labels.validation,
						problem.FromValidationErrors(vErr, p.customMessages),
					),
				)
			} else {
				handleError(app, w, r, problem.BadRequest(err.Error()))
			}
			return in, false
		}
	}
	return *pooled.ptr, true
}

// writeBindError maps extraction errors to the shared error responses.
func writeBindError(app *App, w http.ResponseWriter, r *http.Request, err error, extractionTitle string) {
	if bindErr, ok := errors.AsType[*bind.BindError](err); ok {
		_, isMaxBytes := errors.AsType[*http.MaxBytesError](bindErr.Err)
		switch {
		case bindErr.Source == "body" && errors.Is(bindErr.Err, bind.ErrUnsupportedMediaType):
			handleError(app, w, r, problem.Problemf(
				http.StatusUnsupportedMediaType,
				"Unsupported Media Type",
				"request body must use application/json, a +json media type, or a declared JSON media type",
			))
		case bindErr.Source == "auth":
			if bindErr.Challenge != "" {
				w.Header().Set("WWW-Authenticate", bindErr.Challenge)
			}
			handleError(app, w, r, problem.Unauthorized(bindErr.Err.Error()))
		case isMaxBytes:
			handleError(app, w, r, bindErr.Err)
		default:
			handleError(
				app, w, r,
				problem.ValidationProblem(
					extractionTitle,
					[]problem.InvalidParam{{
						Name:   bindErr.Field,
						In:     bindErr.Source,
						Reason: bindErr.Err.Error(),
					}},
				),
			)
		}
		return
	}
	if prob, ok := errors.AsType[*problem.Details](err); ok {
		handleError(app, w, r, prob)
		return
	}
	handleError(app, w, r, problem.BadRequest(err.Error()))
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

	plan := newRequestPlan[In](app, requestMediaTypes)

	// Compile the response plan once at startup. Plain outputs remain JSON;
	// tagged output structs opt into explicit HTTP metadata.
	responsePlan, err := compileResponse[Out](meta.status, responseMediaType)
	if err != nil {
		return err
	}

	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in, ok := plan.bindAndValidate(app, w, r, httpRequestLabels)
		if !ok {
			return
		}

		out, err := handler(r.Context(), in)
		if err != nil {
			handleError(app, w, r, err)
			return
		}

		if err := responsePlan.write(w, r, out); err != nil {
			handleResponseWriteError(app, w, r, err)
		}
	})

	route := meta.route(method, r.Prefix()+pattern, plan.schema, responsePlan.descriptor())
	return registerEndpoint(r, pattern, h, meta, route)
}

func registerEndpoint(r Router, pattern string, h http.Handler, meta routeMeta, route *Route) error {
	if err := bind.ValidatePathPattern(route.Pattern, route.Schema); err != nil {
		return err
	}
	handler := wrapHandler(wrapHandler(h, meta.middleware), r.Middleware())
	return registerRoute(r, route.Method, pattern, handler, route)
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

func handleError(app *App, w http.ResponseWriter, r *http.Request, err error) {
	app.mu.RLock()
	errorHandler := app.errorHandler
	app.mu.RUnlock()

	app.observeError(r.Context(), err)

	if errorHandler != nil {
		errorHandler(w, r, err)
		return
	}

	prob, ok := errors.AsType[*problem.Details](err)
	if !ok {
		if size, ok := errors.AsType[*http.MaxBytesError](err); ok {
			prob = problem.PayloadTooLarge("request body exceeds maximum allowed size of " + humanBytes(size.Limit))
		} else {
			prob = problem.InternalServerError("internal server error")
		}
	}
	if writeErr := render.Problem(w, prob.Status, prob); writeErr != nil {
		app.observeError(r.Context(), writeErr)
		if !responseCommitted(w) {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		}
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
