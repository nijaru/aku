package aku

import (
	"errors"
	"fmt"
	"net/http"
	"slices"

	openapiapi "github.com/nijaru/aku/openapi"
)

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
	openapi           *openapiapi.Operation
	openapiPatches    []openapiapi.OperationPatch
	openapiError      error
	requestMediaTypes []string
	responseMediaType string
	spa               bool
}

func compileMeta(opts []RouteOption) (routeMeta, error) {
	m := routeMeta{status: http.StatusOK}
	for _, opt := range opts {
		if opt == nil {
			return m, errors.New("nil route option")
		}
		opt(&m)
	}
	if m.openapiError != nil {
		return m, m.openapiError
	}
	if m.openapi != nil && len(m.openapi.Responses) == 0 {
		return m, errors.New("OpenAPI operation must define at least one response")
	}
	if m.status < 200 || m.status > 599 {
		return m, fmt.Errorf("invalid response status %d", m.status)
	}
	for _, mw := range m.middleware {
		if mw == nil {
			return m, errors.New("nil middleware")
		}
	}
	var err error
	m.requestMediaTypes, err = normalizeMediaTypes(m.requestMediaTypes)
	if err != nil {
		return m, err
	}
	m.responseMediaType, err = normalizeMediaType(m.responseMediaType)
	return m, err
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
	tags = slices.Clone(tags)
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
	security = cloneSecurity(security)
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
	err := validateOpenAPIOperation(&operation)
	if err == nil {
		operation = *cloneOpenAPIOperation(&operation)
	}
	return func(m *routeMeta) {
		if m.openapiError == nil {
			m.openapiError = err
		}
		if err == nil {
			m.openapi = &operation
		}
	}
}

// WithOpenAPIPatch adds response, parameter, and tag metadata to the generated
// OpenAPI operation. Patches are documentation-only and compose in option
// order. Existing response fields are preserved unless the patch supplies the
// same content type or header name.
func WithOpenAPIPatch(patch openapiapi.OperationPatch) RouteOption {
	err := validateOpenAPIOperationPatch(patch)
	if err == nil {
		patch = cloneOpenAPIOperationPatch(patch)
	}
	return func(m *routeMeta) {
		if m.openapiError == nil {
			m.openapiError = err
		}
		if err == nil {
			m.openapiPatches = append(m.openapiPatches, patch)
		}
	}
}

// WithJSONRequestMediaTypes adds concrete media types that the typed request
// Body section decodes as JSON. application/json remains accepted. The values
// are also emitted in the route's OpenAPI requestBody.
func WithJSONRequestMediaTypes(mediaTypes ...string) RouteOption {
	mediaTypes = slices.Clone(mediaTypes)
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
	mw = slices.Clone(mw)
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
