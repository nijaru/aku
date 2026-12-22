package aku

import (
	"io"
	"net/http"
	"time"

	"github.com/nijaru/aku/internal/bind"
	"github.com/nijaru/aku/internal/render"
)

// SecurityScheme describes an authentication scheme for the API.
type SecurityScheme struct {
	Type             string
	Description      string
	Name             string // for apiKey
	In               string // for apiKey: "query", "header", "cookie"
	Scheme           string // for http
	BearerFormat     string // for http ("bearer")
	OpenIdConnectUrl string // for openIdConnect
}

// Validator is the interface that wraps the basic Validate method.
type Validator interface {
	Struct(s any) error
}

// ErrorHandler is a function that handles errors returned by handlers or the framework.
type ErrorHandler func(w http.ResponseWriter, r *http.Request, err error)

// ContextKey is a custom type used for context value lookups to avoid collisions
// with built-in string types, satisfying standard go linters (e.g., SA1029).
type ContextKey = bind.ContextKey

// RequestSchema describes the request sections and parameters compiled for a route.
// It is exposed for tooling that inspects Route metadata.
type RequestSchema = bind.Schema

// RequestParameter describes one compiled request parameter.
type RequestParameter = bind.Parameter

// RequestAuthScheme describes an authentication scheme inferred from a route input.
type RequestAuthScheme = bind.AuthScheme

// Binder is the interface that can be implemented by types to customize
// how they are extracted from path, query, or header parameters.
type Binder interface {
	UnmarshalAku(val string) error
}

// Stream represents a streaming response.
type Stream struct {
	Reader      io.Reader
	ContentType string
}

// Event represents a single Server-Sent Event. It is an alias for the
// renderer's event type so SSE channels can be passed through directly.
type Event = render.SSEEvent

// SSE represents a Server-Sent Events response.
type SSE struct {
	Events <-chan Event
}

// Text is a plain-text response body. Use it in an output field tagged
// `body:""` when the response is not JSON.
type Text string

// HTML is an HTML response body. The caller is responsible for producing safe
// HTML; Aku only sets the response media type.
type HTML string

// Bytes is an arbitrary byte response body. Set ContentType on the enclosing
// response when the default application/octet-stream is not appropriate.
type Bytes []byte

// Redirect is an explicit redirect response body. Status must be a 3xx code;
// when it is zero, StatusFound is used.
type Redirect struct {
	Location string
	Status   int
}

// FileResponse describes a seekable file-like response. Aku uses ServeContent
// so range requests, conditional requests, and content length follow the
// standard library behavior.
type FileResponse struct {
	Content     io.ReadSeeker
	Name        string
	ModTime     time.Time
	ContentType string
}

// NoContent is an explicit empty response. Status defaults to 204.
type NoContent struct {
	Status int
}
