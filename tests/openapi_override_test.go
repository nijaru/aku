package aku_test

import (
	"net/http"
	"testing"

	"github.com/nijaru/aku"
	"github.com/nijaru/aku/openapi"
)

func TestOpenAPIOperationOverrideDocumentsRawHandler(t *testing.T) {
	operation := openapi.Operation{
		Summary:     "Health status",
		Description: "Returns the service health status.",
		OperationID: "healthStatus",
		Tags:        []string{"operations"},
		Parameters: []openapi.Parameter{{
			Name:     "verbose",
			In:       "query",
			Required: false,
			Schema:   openapi.Schema{Type: "boolean"},
		}},
		Responses: map[string]openapi.Response{
			"200": {
				Description: "The service is healthy.",
				Content: map[string]openapi.MediaType{
					"application/json": {Schema: openapi.Schema{
						Type: "object",
						Properties: map[string]openapi.Schema{
							"healthy": {Type: "boolean"},
						},
					}},
				},
			},
		},
	}

	app, err := aku.Build(aku.Config{},
		aku.Handle("GET /healthz",
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}),
			aku.WithOpenAPIOperation(operation),
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	// The option clones its input at registration time. Mutating the caller's
	// value after registration must not change the generated document.
	operation.Summary = "mutated"
	operation.Responses["200"] = openapi.Response{Description: "mutated"}

	doc := app.OpenAPIDocument("Health API", "1.0.0")
	op := doc.Paths["/healthz"]["get"]
	if op.Summary != "Health status" {
		t.Fatalf("expected explicit summary, got %q", op.Summary)
	}
	if op.OperationID != "healthStatus" {
		t.Fatalf("expected explicit operation ID, got %q", op.OperationID)
	}
	if len(op.Parameters) != 1 || op.Parameters[0].Name != "verbose" {
		t.Fatalf("expected explicit query parameter, got %+v", op.Parameters)
	}
	response, ok := op.Responses["200"]
	if !ok || response.Description != "The service is healthy." {
		t.Fatalf("expected explicit response, got %+v", op.Responses)
	}
	if response.Content["application/json"].Schema.Properties["healthy"].Type != "boolean" {
		t.Fatalf("expected explicit response schema, got %+v", response.Content)
	}
	if _, ok := op.Responses["204"]; ok {
		t.Fatal("expected runtime status not to add an OpenAPI response")
	}
}

func TestOpenAPIOperationOverrideRequiresResponses(t *testing.T) {
	_, err := aku.Build(aku.Config{},
		aku.Handle("GET /invalid-doc",
			http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
			aku.WithOpenAPIOperation(openapi.Operation{Summary: "missing response"}),
		),
	)
	if err == nil {
		t.Fatal("expected an OpenAPI operation without responses to be rejected")
	}
}

func TestOpenAPIOperationOverrideRespectsInternalRoutes(t *testing.T) {
	app, err := aku.Build(aku.Config{},
		aku.Handle("GET /internal-health",
			http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
			aku.WithInternal(),
			aku.WithOpenAPIOperation(openapi.Operation{
				Responses: map[string]openapi.Response{
					"200": {Description: "internal"},
				},
			}),
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := app.OpenAPIDocument("Health API", "1.0.0").Paths["/internal-health"]; ok {
		t.Fatal("expected internal route to remain hidden")
	}
}
