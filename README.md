# Aku

Aku compiles typed Go handlers into an `http.Handler` and an OpenAPI 3.0 description. It uses `net/http` for routing, middleware and transport, and `encoding/json` for JSON.

## Quick start

```go
package main

import (
    "context"
    "log"
    "net/http"
    "time"

    "github.com/nijaru/aku"
    "github.com/nijaru/aku/docs"
)

type Greeting struct {
    Name string `path:"name"`
    Language *string `query:"lang"`
}

type Message struct {
    Text string `json:"text"`
}

func greet(_ context.Context, in Greeting) (Message, error) {
    prefix := "Hello, "
    if in.Language != nil && *in.Language == "es" {
        prefix = "Hola, "
    }
    return Message{Text: prefix + in.Name}, nil
}

func main() {
    api, err := aku.Build(aku.Config{},
        aku.Get("/greet/{name}", greet, aku.WithSummary("Greet a visitor")),
    )
    if err != nil {
        log.Fatal(err)
    }
    root := http.NewServeMux()
    root.Handle("/", api)
    root.Handle("GET /openapi.json", api.OpenAPIHandler("Greetings", "1.0"))
    root.Handle("GET /docs", docs.SwaggerUIHandler("/openapi.json"))
    srv := &http.Server{Addr: ":8080", Handler: root, ReadHeaderTimeout: 5 * time.Second}
    log.Fatal(srv.ListenAndServe())
}
```

Run `go run ./examples/reference` for typed JSON, multipart upload, webhook input, health probes, an embedded SPA and generated documentation.

## Composition and migration

`aku.Build(config, routes...)` replaces `aku.New` and incremental registration. It validates declarations, compiles binding and rendering plans, and installs the routes in a private `http.ServeMux`. A conflict or invalid declaration returns an error and no API. A completed `*aku.API` is safe to serve concurrently. To change the table, build another API and replace the handler in your application.

```go
func routes(service *Service) aku.Route {
    return aku.Group("/items",
        aku.Get("/{id}", service.Get),
        aku.With(requireAdmin,
            aku.Post("/", service.Create, aku.WithStatus(http.StatusCreated)),
        ),
    )
}
```

- `aku.Group` concatenates path prefixes. `aku.With` applies standard middleware to each child at build time. `aku.WithMiddleware` applies it to one route. Wrap the completed API for global middleware, including unmatched requests: `middleware.Recover(middleware.Logger(api))`.
- `aku.Handle("GET /health", checks.Liveness())` replaces `app.HandleHTTP` and accepts standard handlers. Use `aku.StaticFS("/web", fs, aku.WithSPA())` for static assets with index fallback.
- `api.Routes()` returns detached operation metadata. `api.OpenAPIDocument(title, version)` generates a document. `api.OpenAPIHandler` serializes it once. Mount it and `docs.SwaggerUIHandler` or `docs.RedocUIHandler` outside the API as shown above.
- `aku.WithOpenAPIPatch` augments generated documentation. `aku.WithOpenAPIOperation` replaces it. Neither changes runtime behavior. Use `aku.WithInternal()` to omit a route from the spec.
- `App.Run` and `App.Serve` are gone. Configure timeouts on your `http.Server`. For cancellation and graceful shutdown, use `serverutil.Serve(ctx, srv, listener, 30*time.Second)`. A drain timeout forces closure and returns an error. The application owns signals and hijacked connections, including WebSocket shutdown.

## Requests

```go
type CreateProduct struct {
    Category string `path:"category"`
    Preview *bool `query:"preview"`
    Token string `auth:"bearer"`
    Session *string `cookie:"session"`
    Trace *string `header:"X-Trace"`
    Product struct {
        Name string `json:"name" validate:"required"`
        Price float64 `json:"price" validate:"gt=0"`
    } `body:""`
}
```

Use pointers for optional parameters or `aku:"optional"` to accept a missing value as the zero value. Named `Path`, `Query`, `Header`, `Cookie`, `Auth`, `Ctx`, `Form` and `Body` sections are also supported. A request cannot declare both form and JSON bodies.

`aku.Config{Validator: aku.NewValidator()}` enables go-playground validation with wire names in error messages. Configure custom rules before building. `Validate() error` hooks run independently. `StrictJSON`, `StrictQuery` and `StrictHeader` reject unknown input in their respective sources.

Typed JSON bodies default to 1 MiB. Set `Config.MaxBodyBytes` to change the limit, or use a negative value to disable it. `MaxMultipartMemory` controls multipart memory, not total upload size. Wrap the handler with `middleware.BodySizeLimit` for an overall limit. JSON accepts `application/json` and `+json` media types. `WithJSONRequestMediaTypes` declares additional concrete types.

Credential extraction does **not** verify identity or grant authorization. Applications own verification, sessions and access policy. Browser applications can opt into `middleware.CSRF`.

## Responses and errors

Plain outputs are JSON. `aku.Response[T]` adds status and headers to a typed body:

```go
return aku.Response[Product]{
    Status: http.StatusCreated,
    Header: http.Header{"Location": {"/products/42"}},
    Body: product,
}, nil
```

Zero status uses the route default. Use tagged `status`, `header`, `cookie` and `body` fields when the individual response headers should appear in generated documentation. `WithResponseMediaType` changes the content type, not the serializer.

Other representations include `aku.Text`, `aku.HTML`, `aku.Bytes`, `aku.NoContent`, `aku.Redirect`, `aku.FileResponse`, `aku.Stream` and `aku.SSE`. File responses use `http.ServeContent`. Reader responses close `io.ReadCloser` values even when a 204, 205 or 304 status suppresses the body. `SSE.Send` produces events synchronously; return the first emit error and honor cancellation. `aku.Events(ch)` adapts an existing event channel. See [streaming](examples/streaming/main.go).

Typed endpoint failures use RFC 9457 problems. `Config.MapError` maps domain errors to `*problem.Details`; nil keeps the default mapping. `Config.ObserveError` receives the original handler error. After commitment, write failures are observed rather than replaced with another response. Unmatched paths and methods use native `ServeMux` 404 and 405 responses. Raw handlers own their responses.

Use `compress.Handler(api)` from `github.com/nijaru/aku/compress` for optional Brotli, Zstandard or gzip compression. Partial content and `Cache-Control: no-transform` bypass compression. Eligible responses normally wait for 1024 bytes; an early flush sends the buffered prefix uncompressed. When the client excludes identity, eligible writes skip the size threshold. If no supported coding can be applied and identity is excluded, the middleware returns 406 instead of sending an unencoded body. Writes and `ResponseController.Flush` then return `http.ErrBodyNotAllowed` so producers can stop.

## Development

Requires Go 1.26.12 or later. This branch temporarily uses a sibling checkout of `github.com/nijaru/brotli` at `../brotli` through a local `go.mod` replacement. CI checks out the pinned sibling revision. To reproduce that layout locally, run these commands from a fresh Aku checkout before building:

```sh
git clone https://github.com/nijaru/brotli.git ../brotli
git -C ../brotli checkout --detach 03118a0fe1c4daeb62d9a27d07cb696778af4298
```

- `make hooks` installs the repository formatting hook.
- `make check` checks formatting, tests and builds.
- `go test -race ./...` checks concurrent behavior.
- `go test ./tests -run '^$' -bench . -benchmem` measures routing, compilation, binding, rendering, compression and tracing.

`github.com/nijaru/aku/test` provides fluent assertions over `httptest`: `test.Test(t, api).Get("/items").ExpectStatus(http.StatusOK)`. It accepts any `http.Handler`.

## License

MIT
