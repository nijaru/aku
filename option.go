package aku

import (
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/nijaru/aku/internal/bind"
	openapiapi "github.com/nijaru/aku/openapi"
)

// Option configures an App instance.
type Option func(*App)

// WithGlobalMiddleware adds global middleware to the application.
func WithGlobalMiddleware(mw ...func(http.Handler) http.Handler) Option {
	return func(a *App) {
		a.middleware = append(a.middleware, mw...)
		a.refreshHandler()
	}
}

// WithValidator sets a custom validator for the application.
func WithValidator(v Validator) Option {
	return func(a *App) {
		a.validator = v

		// If it's the standard go-playground validator, we can make it aware of our tags
		if gpv, ok := v.(*validator.Validate); ok {
			gpv.RegisterTagNameFunc(func(fld reflect.StructField) string {
				// Try JSON first, then Query, Header, Cookie, Path, and Form.
				for _, tag := range []string{"json", "query", "header", "cookie", "path", "form"} {
					name := strings.Split(fld.Tag.Get(tag), ",")[0]
					if name != "" && name != "-" {
						return name
					}
				}
				return fld.Name
			})
		}
	}
}

// WithErrorHandler sets a custom error handler for the application.
func WithErrorHandler(h ErrorHandler) Option {
	return func(a *App) {
		a.errorHandler = h
	}
}

// WithShutdownTimeout sets the timeout for graceful shutdown.
func WithShutdownTimeout(d time.Duration) Option {
	return func(a *App) {
		a.ShutdownTimeout = d
	}
}

// ServerTimeouts configures the HTTP server created by App.Run.
//
// App.Run defaults to bounded production server timeouts. Set fields to zero
// only when an endpoint intentionally needs unbounded reads or writes, such as
// long-lived streaming.
type ServerTimeouts struct {
	ReadHeader time.Duration
	Read       time.Duration
	Write      time.Duration
	Idle       time.Duration
}

// WithServerTimeouts sets the HTTP server timeouts used by App.Run.
func WithServerTimeouts(t ServerTimeouts) Option {
	return func(a *App) {
		a.ReadHeaderTimeout = t.ReadHeader
		a.ReadTimeout = t.Read
		a.WriteTimeout = t.Write
		a.IdleTimeout = t.Idle
	}
}

// WithMaxMultipartMemory sets the maximum memory to use for multipart forms.
func WithMaxMultipartMemory(max int64) Option {
	return func(a *App) {
		a.MaxMultipartMemory = max
	}
}

// WithMaxBodyBytes sets the maximum size of a typed JSON request body.
// A zero value disables the framework limit; middleware can still apply a
// separate limit to all handlers.
func WithMaxBodyBytes(max int64) Option {
	return func(a *App) {
		a.MaxBodyBytes = max
	}
}

// WithStrictJSON rejects unknown JSON object members in typed request bodies.
func WithStrictJSON() Option {
	return func(a *App) {
		if a.bindConfig == nil {
			a.bindConfig = &bind.Config{}
		}
		a.bindConfig.StrictJSON = true
	}
}

// WithStrictQuery enables strict mode for query parameters.
// If enabled, requests with unknown query parameters will return a 422 Unprocessable Entity.
func WithStrictQuery() Option {
	return func(a *App) {
		if a.bindConfig == nil {
			a.bindConfig = &bind.Config{}
		}
		a.bindConfig.StrictQuery = true
	}
}

// WithStrictHeader enables strict mode for header parameters.
// If enabled, requests with unknown header parameters will return a 422 Unprocessable Entity.
func WithStrictHeader() Option {
	return func(a *App) {
		if a.bindConfig == nil {
			a.bindConfig = &bind.Config{}
		}
		a.bindConfig.StrictHeader = true
	}
}

// RouteOption configures a specific route at registration time.
type RouteOption func(*routeMeta)

type routeMeta struct {
	status            int
	summary           string
	description       string
	operationID       string
	deprecated        bool
	internal          bool
	tags              []string
	security          []map[string][]string
	middleware        []func(http.Handler) http.Handler
	schema            *bind.Schema
	openapi           *openapiapi.Operation
	openapiPatches    []openapiapi.OperationPatch
	openapiError      error
	requestMediaTypes []string
	responseMediaType string
	spa               bool
}

func defaultRouteMeta() routeMeta {
	return routeMeta{
		status: http.StatusOK,
	}
}

// WithStatus overrides the success HTTP status code for a route.
func WithStatus(code int) RouteOption {
	return func(m *routeMeta) {
		m.status = code
	}
}

// WithSummary sets the summary for a route.
func WithSummary(s string) RouteOption {
	return func(m *routeMeta) {
		m.summary = s
	}
}

// WithDescription sets the description for a route.
func WithDescription(s string) RouteOption {
	return func(m *routeMeta) {
		m.description = s
	}
}

// WithOperationID sets the OpenAPI operation ID for a route.
func WithOperationID(id string) RouteOption {
	return func(m *routeMeta) {
		m.operationID = id
	}
}

// WithDeprecated marks the route as deprecated in OpenAPI.
func WithDeprecated() RouteOption {
	return func(m *routeMeta) {
		m.deprecated = true
	}
}

// WithInternal marks the route as internal, hiding it from OpenAPI.
func WithInternal() RouteOption {
	return func(m *routeMeta) {
		m.internal = true
	}
}

// WithTags adds OpenAPI tags to a route.
func WithTags(tags ...string) RouteOption {
	return func(m *routeMeta) {
		m.tags = append(m.tags, tags...)
	}
}

// WithTag adds a single OpenAPI tag to a route.
func WithTag(tag string) RouteOption {
	return func(m *routeMeta) {
		m.tags = append(m.tags, tag)
	}
}

// WithSecurity adds OpenAPI security requirements to a route.
func WithSecurity(security ...map[string][]string) RouteOption {
	return func(m *routeMeta) {
		m.security = append(m.security, security...)
	}
}

// WithSecurityName adds a simple security requirement by name with no scopes.
func WithSecurityName(name string) RouteOption {
	return func(m *routeMeta) {
		m.security = append(m.security, map[string][]string{name: {}})
	}
}

// WithOpenAPIOperation replaces the generated OpenAPI operation for a route.
//
// This is a documentation-only escape hatch for raw handlers or routes whose
// wire contract cannot be inferred from a typed Aku handler. The route method
// and pattern still come from registration, and runtime behavior is unchanged.
// The operation must define at least one response.
func WithOpenAPIOperation(operation openapiapi.Operation) RouteOption {
	return func(m *routeMeta) {
		if m.openapiError == nil {
			m.openapiError = validateOpenAPIOperation(&operation)
		}
		m.openapi = cloneOpenAPIOperation(&operation)
	}
}

// WithOpenAPIPatch adds response, parameter, and tag metadata to the generated
// OpenAPI operation. Patches are documentation-only and compose in option
// order. Existing response fields are preserved unless the patch supplies the
// same content type or header name.
func WithOpenAPIPatch(patch openapiapi.OperationPatch) RouteOption {
	return func(m *routeMeta) {
		if m.openapiError == nil {
			m.openapiError = validateOpenAPIOperationPatch(patch)
		}
		m.openapiPatches = append(m.openapiPatches, cloneOpenAPIOperationPatch(patch))
	}
}

// WithJSONRequestMediaTypes adds concrete media types that the typed request
// Body section decodes as JSON. application/json remains accepted. The values
// are also emitted in the route's OpenAPI requestBody.
func WithJSONRequestMediaTypes(mediaTypes ...string) RouteOption {
	return func(m *routeMeta) {
		m.requestMediaTypes = append(m.requestMediaTypes, mediaTypes...)
	}
}

// WithResponseMediaType sets the concrete media type for a typed response.
// Aku still owns serialization: JSON values are encoded as JSON, text values
// as text, and byte/reader values as bytes. The same media type is emitted in
// OpenAPI. A raw handler uses it as a default only when it has not set one.
func WithResponseMediaType(mediaType string) RouteOption {
	return func(m *routeMeta) {
		m.responseMediaType = mediaType
	}
}

// WithMiddleware adds route-local middleware.
func WithMiddleware(mw ...func(http.Handler) http.Handler) RouteOption {
	return func(m *routeMeta) {
		m.middleware = append(m.middleware, mw...)
	}
}

// WithSPA enables single-page application mode for static file serving.
// If enabled, 404s will fallback to index.html at the root of the static directory.
func WithSPA() RouteOption {
	return func(m *routeMeta) {
		m.spa = true
	}
}
