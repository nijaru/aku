package aku_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nijaru/aku"
	"github.com/nijaru/aku/openapi"
)

type vendorRequest struct {
	Body struct {
		Name string `json:"name"`
	}
}

type vendorResponse struct {
	Message string `json:"message"`
}

func vendorHandler(_ context.Context, in vendorRequest) (vendorResponse, error) {
	return vendorResponse{Message: in.Body.Name}, nil
}

func TestCustomJSONMediaTypesShareRuntimeAndOpenAPIContract(t *testing.T) {
	app, err := aku.Build(aku.Config{},
		aku.Post("/vendor",
			vendorHandler,
			aku.WithJSONRequestMediaTypes("application/vnd.aku"),
			aku.WithResponseMediaType("application/vnd.aku+json"),
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodPost,
		"/vendor",
		strings.NewReader(`{"name":"aku"}`),
	)
	req.Header.Set("Content-Type", "application/vnd.aku")
	app.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/vnd.aku+json" {
		t.Fatalf("expected custom response media type, got %q", got)
	}
	var response vendorResponse
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.Message != "aku" {
		t.Fatalf("unexpected response: %+v", response)
	}

	doc := app.OpenAPIDocument("Vendor API", "1.0.0")
	op := doc.Paths["/vendor"]["post"]
	if _, ok := op.RequestBody.Content["application/vnd.aku"]; !ok {
		t.Fatalf("expected custom request media type, got %+v", op.RequestBody.Content)
	}
	if _, ok := op.Responses["200"].Content["application/vnd.aku+json"]; !ok {
		t.Fatalf("expected custom response media type, got %+v", op.Responses["200"].Content)
	}
}

func TestOpenAPIPatchAddsDocumentationWithoutReplacingGeneratedContract(t *testing.T) {
	example := map[string]any{"reason": "forbidden"}
	patch := openapi.OperationPatch{
		Tags: []string{"admin"},
		Responses: map[string]openapi.Response{
			"403": {
				Description: "The caller is not allowed to access this resource.",
				Content: map[string]openapi.MediaType{
					"application/problem+json": {Schema: openapi.Schema{
						Type:    "object",
						Example: example,
						Enum:    []any{uint64(9007199254740993)},
					}},
				},
			},
		},
	}

	app, err := aku.Build(aku.Config{},
		aku.Get("/admin", func(context.Context, struct{}) (vendorResponse, error) {
			return vendorResponse{Message: "ok"}, nil
		}, aku.WithOpenAPIPatch(patch)),
	)
	if err != nil {
		t.Fatal(err)
	}
	example["reason"] = "mutated"
	patch.Tags[0] = "mutated"

	doc := app.OpenAPIDocument("Admin API", "1.0.0")
	op := doc.Paths["/admin"]["get"]
	if len(op.Tags) != 1 || op.Tags[0] != "admin" {
		t.Fatalf("expected patch tag, got %+v", op.Tags)
	}
	if _, ok := op.Responses["200"]; !ok {
		t.Fatal("expected generated success response to remain")
	}
	response, ok := op.Responses["403"]
	if !ok {
		t.Fatalf("expected patched 403 response, got %+v", op.Responses)
	}
	if response.Content["application/problem+json"].Schema.Example.(map[string]any)["reason"] != "forbidden" {
		t.Fatalf("expected cloned response example, got %+v", response.Content)
	}
	data, err := doc.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "9007199254740993") {
		t.Fatalf("expected large enum value to retain precision, got %s", data)
	}
}

func TestOpenAPIRejectsUnsupportedExamples(t *testing.T) {
	_, err := aku.Build(aku.Config{},
		aku.Handle("GET /invalid-example",
			http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
			aku.WithOpenAPIOperation(openapi.Operation{
				Responses: map[string]openapi.Response{
					"200": {Content: map[string]openapi.MediaType{
						"application/json": {Schema: openapi.Schema{Example: func() {}}},
					}},
				},
			}),
		),
	)
	if err == nil {
		t.Fatal("expected unsupported OpenAPI example to be rejected")
	}
}

func TestCustomMediaTypeValidation(t *testing.T) {
	for _, mediaType := range []string{"application/*", "json"} {
		t.Run(mediaType, func(t *testing.T) {
			_, err := aku.Build(aku.Config{},
				aku.Get("/invalid-media",
					func(context.Context, struct{}) (vendorResponse, error) {
						return vendorResponse{}, nil
					},
					aku.WithResponseMediaType(mediaType),
				),
			)
			if err == nil {
				t.Fatal("expected invalid response media type to be rejected")
			}
		})
	}
}

func TestOpenAPIRejectsRecursiveSchemas(t *testing.T) {
	schema := openapi.Schema{Type: "object"}
	schema.AdditionalProperties = &schema
	_, err := aku.Build(aku.Config{},
		aku.Handle("GET /recursive-schema",
			http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
			aku.WithOpenAPIOperation(openapi.Operation{
				Responses: map[string]openapi.Response{
					"200": {Content: map[string]openapi.MediaType{
						"application/json": {Schema: schema},
					}},
				},
			}),
		),
	)
	if err == nil {
		t.Fatal("expected recursive OpenAPI schema to be rejected")
	}
}

func TestNilRawHandlerIsRejected(t *testing.T) {
	_, err := aku.Build(aku.Config{},
		aku.Handle("GET /nil", nil),
	)
	if err == nil {
		t.Fatal("expected nil raw handler to be rejected")
	}
}

type structuredSSEResponse struct {
	Body aku.SSE `body:""`
}

func TestCustomMediaTypeRejectsStructuredSSE(t *testing.T) {
	_, err := aku.Build(aku.Config{},
		aku.Get("/sse",
			func(context.Context, struct{}) (structuredSSEResponse, error) {
				return structuredSSEResponse{}, nil
			},
			aku.WithResponseMediaType("application/vnd.aku.sse"),
		),
	)
	if err == nil {
		t.Fatal("expected custom media type for structured SSE to be rejected")
	}
}

type structuredStreamResponse struct {
	Body aku.Stream `body:""`
}

func TestCustomMediaTypeAppliesToStructuredStream(t *testing.T) {
	app, err := aku.Build(aku.Config{},
		aku.Get("/stream",
			func(context.Context, struct{}) (structuredStreamResponse, error) {
				return structuredStreamResponse{Body: aku.Stream{
					Reader:      strings.NewReader("stream"),
					ContentType: "text/plain",
				}}, nil
			},
			aku.WithResponseMediaType("application/vnd.aku.stream"),
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/stream", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "stream" {
		t.Fatalf("unexpected stream response: %d %q", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/vnd.aku.stream" {
		t.Fatalf("expected configured stream media type, got %q", got)
	}
}

func TestRawResponseMediaTypeIsDocumentedAndDefaulted(t *testing.T) {
	app, err := aku.Build(aku.Config{},
		aku.Handle("GET /raw",
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte("raw"))
			}),
			aku.WithResponseMediaType("application/vnd.aku.raw"),
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/raw", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "raw" {
		t.Fatalf("unexpected raw response: %d %q", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/vnd.aku.raw" {
		t.Fatalf("expected default raw media type, got %q", got)
	}

	op := app.OpenAPIDocument("Raw API", "1.0.0").Paths["/raw"]["get"]
	if _, ok := op.Responses["200"].Content["application/vnd.aku.raw"]; !ok {
		t.Fatalf(
			"expected raw response media type in OpenAPI, got %+v",
			op.Responses["200"].Content,
		)
	}
}
