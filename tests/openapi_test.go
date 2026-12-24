package aku_test

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/nijaru/aku/docs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nijaru/aku"
)

type UserRequest struct {
	Path struct {
		ID string `path:"id"`
	}
	Query struct {
		Verbose bool `query:"verbose"`
	}
}

type UserResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func GetUser(ctx context.Context, in UserRequest) (*UserResponse, error) {
	return &UserResponse{ID: in.Path.ID, Name: "aku"}, nil
}

func TestOpenAPI(t *testing.T) {
	app := aku.New()
	aku.Get(
		app, "/users/{id}", GetUser,
		aku.WithSummary("Get a user"),
		aku.WithDescription("Returns a user by their ID"),
		aku.WithTags("Users"),
	)

	doc := app.OpenAPIDocument("My API", "1.0.0")
	if doc.Info.Title != "My API" {
		t.Errorf("expected title My API, got %s", doc.Info.Title)
	}

	path, ok := doc.Paths["/users/{id}"]
	if !ok {
		t.Fatal("expected path /users/{id} to be present in OpenAPI doc")
	}

	op := path["get"]
	if op == nil {
		t.Fatal("expected get operation to be present")
	}

	if op.Summary != "Get a user" {
		t.Errorf("expected summary 'Get a user', got %q", op.Summary)
	}

	if len(op.Tags) != 1 || op.Tags[0] != "Users" {
		t.Errorf("expected tags [Users], got %v", op.Tags)
	}

	// Verify parameter extraction in OpenAPI
	if len(op.Parameters) != 2 {
		t.Errorf("expected 2 parameters (path + query), got %d", len(op.Parameters))
	}

	// Check JSON output
	data, err := doc.JSON()
	if err != nil {
		t.Fatalf("failed to generate JSON: %v", err)
	}

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("failed to unmarshal generated JSON: %v", err)
	}

	if raw["openapi"] != "3.0.3" {
		t.Errorf("expected openapi 3.0.3, got %v", raw["openapi"])
	}

	// Verify components
	components := raw["components"].(map[string]any)
	schemas := components["schemas"].(map[string]any)
	if _, ok := schemas["github.com.nijaru.aku.UserResponse"]; !ok {
		t.Errorf(
			"expected github.com.nijaru.aku.UserResponse in components/schemas, but got %v",
			schemas,
		)
	}
}

func TestOpenAPI_Advanced(t *testing.T) {
	app := aku.New()

	type AdvancedRequest struct {
		Query struct {
			Age int `query:"age" validate:"min=18,max=120"`
		}
		Form struct {
			Name   string                `form:"name" validate:"required"`
			Avatar *multipart.FileHeader `form:"avatar"`
		}
	}

	aku.Post(app, "/advanced", func(ctx context.Context, in AdvancedRequest) (*aku.SSE, error) {
		return &aku.SSE{}, nil
	})

	doc := app.OpenAPIDocument("Advanced API", "1.1.0")
	path := doc.Paths["/advanced"]["post"]

	// Verify validation on Query
	ageParam := path.Parameters[0]
	if ageParam.Name != "age" {
		t.Fatalf("expected age param, got %s", ageParam.Name)
	}
	if *ageParam.Schema.Minimum != 18 || *ageParam.Schema.Maximum != 120 {
		t.Errorf(
			"expected age validation 18-120, got min=%v, max=%v",
			*ageParam.Schema.Minimum,
			*ageParam.Schema.Maximum,
		)
	}

	// Verify Form in RequestBody
	formBody := path.RequestBody.Content["multipart/form-data"]
	if formBody.Schema.Type != "object" {
		t.Errorf("expected object form body, got %s", formBody.Schema.Type)
	}
	if formBody.Schema.Properties["avatar"].Format != "binary" {
		t.Errorf(
			"expected binary avatar, got format %s",
			formBody.Schema.Properties["avatar"].Format,
		)
	}
	if len(formBody.Schema.Required) != 1 || formBody.Schema.Required[0] != "name" {
		t.Errorf("expected name to be required in form, got %v", formBody.Schema.Required)
	}

	// Verify SSE Response
	res := path.Responses["200"]
	if _, ok := res.Content["text/event-stream"]; !ok {
		t.Errorf("expected text/event-stream response, got %v", res.Content)
	}
}

func TestOpenAPI_DocumentsConcreteReaderOutputsAsBinary(t *testing.T) {
	app := aku.New()
	aku.Get(app, "/download", func(ctx context.Context, in struct{}) (*bytes.Reader, error) {
		return bytes.NewReader([]byte("download")), nil
	})

	response := app.OpenAPIDocument("Reader API", "1.0.0").Paths["/download"]["get"].Responses["200"]
	media, ok := response.Content["application/octet-stream"]
	if !ok || media.Schema.Format != "binary" {
		t.Fatalf("expected concrete reader to be documented as binary, got %+v", response.Content)
	}
}

func TestOpenAPI_UIEscapesSpecURL(t *testing.T) {
	specURL := `/openapi.json";alert(1);//`

	rec := httptest.NewRecorder()
	docs.SwaggerUIHandler(specURL).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs", nil))

	if strings.Contains(rec.Body.String(), specURL) {
		t.Fatal("Swagger UI rendered an unescaped spec URL")
	}
	if !strings.Contains(rec.Body.String(), `url: "/openapi.json\";alert(1);//"`) {
		t.Fatalf(
			"Swagger UI did not render the expected escaped JavaScript string: %s",
			rec.Body.String(),
		)
	}
	if !strings.Contains(
		rec.Header().Get("Content-Security-Policy"),
		"script-src 'self' https://cdnjs.cloudflare.com 'nonce-",
	) {
		t.Fatal("Swagger UI did not set a nonce-based CSP")
	}

	rec = httptest.NewRecorder()
	docs.RedocUIHandler(`/openapi.json" onload="alert(1)`).ServeHTTP(
		rec,
		httptest.NewRequest(http.MethodGet, "/redoc", nil),
	)
	if strings.Contains(rec.Body.String(), `" onload="`) {
		t.Fatal("Redoc UI rendered an unescaped attribute value")
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "https://cdn.redoc.ly") {
		t.Fatal("Redoc UI did not set a CSP for its pinned script")
	}
}

func TestOpenAPIHandlerReflectsRoutesRegisteredAfterFirstRequest(t *testing.T) {
	app := aku.New()
	app.OpenAPI("/openapi.json", "Dynamic API", "1.0.0")

	requestSpec := func() map[string]any {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected OpenAPI status 200, got %d", rec.Code)
		}
		var doc map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("decode OpenAPI document: %v", err)
		}
		return doc
	}

	if paths := requestSpec()["paths"].(map[string]any); len(paths) != 0 {
		t.Fatalf("expected no API routes initially, got %v", paths)
	}

	aku.Get(app, "/late", func(ctx context.Context, in struct{}) (string, error) {
		return "late", nil
	})

	paths := requestSpec()["paths"].(map[string]any)
	if _, ok := paths["/late"]; !ok {
		t.Fatalf("expected late route in refreshed OpenAPI document: %v", paths)
	}
}
