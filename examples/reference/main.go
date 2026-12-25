// Command reference is a small, runnable Aku application that demonstrates the
// framework's main API-first integration points in one place.
package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/nijaru/aku/docs"

	"github.com/nijaru/aku"
	"github.com/nijaru/aku/file"
	"github.com/nijaru/aku/middleware"
	"github.com/nijaru/aku/openapi"
)

//go:embed web/*
var webFiles embed.FS

type item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type itemRequest struct {
	Token   string  `auth:"bearer"`
	Session *string `              cookie:"session"`
	ID      string  `                               path:"id"`
	Body    struct {
		Name string `json:"name" validate:"required"`
	} `                                         body:""`
}

type uploadRequest struct {
	Form struct {
		Name  string                `form:"name" validate:"required"`
		Photo *multipart.FileHeader `form:"photo" aku:"required"`
	}
}

type webhookRequest struct {
	Signature string `header:"X-Signature"`
	Body      struct {
		Event string `json:"event" validate:"required"`
	}
}

type uploadResponse struct {
	Name        string `json:"name"`
	Filename    string `json:"filename"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
}

func createItem(_ context.Context, in itemRequest) (aku.Response[item], error) {
	cookie := http.Cookie{Name: "aku-example", Value: "1", HttpOnly: true}
	return aku.Response[item]{
		Header: http.Header{"Location": {"/api/items/" + in.ID}, "Set-Cookie": {cookie.String()}},
		Body:   item{ID: in.ID, Name: in.Body.Name},
	}, nil
}

func uploadFile(_ context.Context, in uploadRequest) (uploadResponse, error) {
	uploaded := file.File{Header: in.Form.Photo}
	if err := uploaded.Validate(5<<20, "text/plain; charset=utf-8"); err != nil {
		return uploadResponse{}, err
	}

	contentType, err := uploaded.ContentType()
	if err != nil {
		return uploadResponse{}, err
	}

	return uploadResponse{
		Name:        in.Form.Name,
		Filename:    in.Form.Photo.Filename,
		Size:        in.Form.Photo.Size,
		ContentType: contentType,
	}, nil
}

func receiveWebhook(_ context.Context, in webhookRequest) (map[string]string, error) {
	return map[string]string{
		"event":     in.Body.Event,
		"signature": in.Signature,
	}, nil
}

func landingPage(context.Context, struct{}) (aku.HTML, error) {
	return aku.HTML(
		"<h1>Aku reference app</h1><p>API-first, standard-library composition.</p>",
	), nil
}

func newApp() (http.Handler, error) {
	webRoot, err := fs.Sub(webFiles, "web")
	if err != nil {
		return nil, err
	}

	checks := middleware.NewHealthChecker()
	checks.Add("database", middleware.HealthyCheck)

	api, err := aku.Build(aku.Config{Validator: aku.NewValidator()},
		aku.Handle("GET /health", checks.Liveness()),
		aku.Handle("GET /ready", checks.Readiness()),
		aku.Post(
			"/api/items/{id}",
			createItem,
			aku.WithStatus(http.StatusCreated),
			aku.WithSummary("Create an item"),
			aku.WithTag("Items"),
		),
		aku.Post(
			"/api/uploads",
			uploadFile,
			aku.WithSummary("Upload a text file"),
			aku.WithTag("Uploads"),
		),
		aku.Post(
			"/webhooks/provider",
			receiveWebhook,
			aku.WithSummary("Receive a provider webhook"),
			aku.WithTag("Webhooks"),
			aku.WithJSONRequestMediaTypes("application/vnd.reference.webhook+json"),
		),
		aku.Get(
			"/",
			landingPage,
			aku.WithSummary("Render the reference landing page"),
		),
		aku.Handle("GET /api/version",
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				_, _ = fmt.Fprintln(w, "aku-reference/1.0")
			}),
			aku.WithSummary("Show the running example version"),
			aku.WithResponseMediaType("text/plain"),
			aku.WithOpenAPIPatch(openapi.OperationPatch{
				Responses: map[string]openapi.Response{
					"200": {
						Description: "The running Aku version.",
						Content: map[string]openapi.MediaType{
							"text/plain": {Schema: openapi.Schema{Type: "string"}},
						},
					},
				},
			}),
		),
		aku.StaticFS("/web", http.FS(webRoot), aku.WithSPA()),
	)
	if err != nil {
		return nil, err
	}
	root := http.NewServeMux()
	root.Handle("GET /openapi.json", api.OpenAPIHandler("Aku Reference API", "1.0.0"))
	root.Handle("GET /docs", docs.SwaggerUIHandler("/openapi.json"))
	root.Handle("GET /redoc", docs.RedocUIHandler("/openapi.json"))
	root.Handle("/", api)
	limit := middleware.BodySizeLimit(middleware.BodySizeLimitConfig{MaxBodyBytes: 8 << 20})
	return middleware.Recover(middleware.RequestID(middleware.Logger(limit(root)))), nil
}

func main() {
	app, err := newApp()
	if err != nil {
		log.Fatal(err)
	}
	log.Println("Aku reference app listening on http://localhost:8080/web/")
	log.Println("API docs available at http://localhost:8080/docs")
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           app,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}
