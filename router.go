package aku

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"reflect"
	"slices"
	"sync"

	"github.com/go-playground/validator/v10"
	"github.com/nijaru/aku/internal/bind"
	"github.com/nijaru/aku/internal/bytesize"
	"github.com/nijaru/aku/internal/render"
	"github.com/nijaru/aku/problem"
)

// Handler is the canonical typed handler signature.
type Handler[In any, Out any] func(context.Context, In) (Out, error)

// requestPlan owns the compiled extractor, validation policy, and scratch
// storage shared by HTTP requests or WebSocket handshakes for one endpoint.
type requestPlan[In any] struct {
	validator      Validator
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

func newRequestPlan[In any](app *policy, mediaTypes []string) (*requestPlan[In], error) {
	extractor, schema, err := bind.Compile[In](mediaTypes)
	if err != nil {
		return nil, err
	}
	plan := &requestPlan[In]{
		validator:      app.validator,
		extractor:      extractor,
		schema:         schema,
		bindConfig:     app.bindConfig,
		customMessages: bind.GetCustomMessages(reflect.TypeFor[In]()),
	}
	plan.pool.New = func() any {
		ptr := new(In)
		return &pooledRequest[In]{
			ptr: ptr,
			val: reflect.ValueOf(ptr).Elem(),
		}
	}
	return plan, nil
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
	app *policy,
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
	if p.validator != nil {
		if err := p.validator.Struct(pooled.ptr); err != nil {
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
func writeBindError(
	app *policy,
	w http.ResponseWriter,
	r *http.Request,
	err error,
	extractionTitle string,
) {
	if bindErr, ok := errors.AsType[*bind.BindError](err); ok {
		_, isMaxBytes := errors.AsType[*http.MaxBytesError](bindErr.Err)
		_, isPathError := errors.AsType[*fs.PathError](bindErr.Err)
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
		case isMaxBytes || isPathError:
			handleError(app, w, r, bindErr.Err)
		default:
			reason := bindErr.Err.Error()
			if bindErr.Source == "form" && bindErr.Field == "" {
				reason = "invalid form data"
			}
			handleError(
				app, w, r,
				problem.ValidationProblem(
					extractionTitle,
					[]problem.InvalidParam{{
						Name:   bindErr.Field,
						In:     bindErr.Source,
						Reason: reason,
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

// Get declares a GET route.
func Get[In any, Out any](
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) Route {
	return register(http.MethodGet, pattern, handler, opts...)
}

// Post declares a POST route.
func Post[In any, Out any](
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) Route {
	return register(http.MethodPost, pattern, handler, opts...)
}

// Put declares a PUT route.
func Put[In any, Out any](
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) Route {
	return register(http.MethodPut, pattern, handler, opts...)
}

// Patch declares a PATCH route.
func Patch[In any, Out any](
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) Route {
	return register(http.MethodPatch, pattern, handler, opts...)
}

// Delete declares a DELETE route.
func Delete[In any, Out any](
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) Route {
	return register(http.MethodDelete, pattern, handler, opts...)
}

// Options declares an OPTIONS route.
func Options[In any, Out any](
	pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) Route {
	return register(http.MethodOptions, pattern, handler, opts...)
}

// register declares a route with the router.
func register[In any, Out any](
	method, pattern string,
	handler Handler[In, Out],
	opts ...RouteOption,
) Route {
	opts = slices.Clone(opts)
	return Route{func(r scope) error {
		app := r.policy

		if handler == nil {
			return errors.New("handler must not be nil")
		}

		meta, err := compileMeta(opts)
		if err != nil {
			return err
		}
		plan, err := newRequestPlan[In](app, meta.requestMediaTypes)
		if err != nil {
			return err
		}

		// Compile the response plan once at startup. Plain outputs remain JSON;
		// tagged output structs opt into explicit HTTP metadata.
		responsePlan, err := compileResponse[Out](meta.status, meta.responseMediaType)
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

		route := meta.route(method, r.prefix+pattern, plan.schema, responsePlan.descriptor())
		return registerEndpoint(r, h, meta, route)
	}}
}

func registerEndpoint(r scope, h http.Handler, meta routeMeta, route *Operation) error {
	if err := bind.ValidatePathPattern(route.Pattern, route.Schema); err != nil {
		return err
	}
	return r.mount(route.Method+" "+route.Pattern, wrapHandler(h, meta.middleware), route)
}

func handleError(app *policy, w http.ResponseWriter, r *http.Request, err error) {
	app.observeError(r.Context(), err)
	if app.mapError != nil {
		if mapped := app.mapError(r.Context(), err); mapped != nil {
			err = mapped
		}
	}
	prob, ok := errors.AsType[*problem.Details](err)
	if !ok {
		if size, ok := errors.AsType[*http.MaxBytesError](err); ok {
			prob = problem.PayloadTooLarge(
				"request body exceeds maximum allowed size of " + bytesize.HumanBytes(size.Limit),
			)
		} else {
			prob = problem.InternalServerError("internal server error")
		}
	}
	if writeErr := render.Problem(w, prob.Status, prob); writeErr != nil {
		app.observeError(r.Context(), writeErr)
		if _, committed := errors.AsType[*render.CommittedError](writeErr); !committed {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		}
	}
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
