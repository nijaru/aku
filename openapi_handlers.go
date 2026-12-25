package aku

import (
	"net/http"
	"strings"

	"github.com/nijaru/aku/internal/contract"
	internalopenapi "github.com/nijaru/aku/internal/openapi"
	"github.com/nijaru/aku/openapi"
)

// OpenAPIDocument generates an OpenAPI 3.0 document for the application.
func (a *API) OpenAPIDocument(title, version string) *openapi.Document {
	operations := make([]*contract.Operation, 0, len(a.routes))
	routes := a.Routes()
	for _, route := range routes {
		if route.response.Kind != "" {
			operations = append(operations, route.operation())
		}
	}

	schemes := make(map[string]openapi.SecurityScheme, len(a.securitySchemes))
	for name, s := range a.securitySchemes {
		schemes[name] = openapi.SecurityScheme{
			Type:             s.Type,
			Description:      s.Description,
			Name:             s.Name,
			In:               s.In,
			Scheme:           s.Scheme,
			BearerFormat:     s.BearerFormat,
			OpenIdConnectUrl: s.OpenIdConnectUrl,
		}
	}

	for _, route := range routes {
		if route.Internal || route.Schema == nil {
			continue
		}
		for _, auth := range route.Schema.Auth {
			if _, exists := schemes[auth.Name]; !exists {
				schemes[auth.Name] = openapi.SecurityScheme{
					Type: auth.Type, Description: auth.Description, Scheme: auth.Scheme,
					BearerFormat: auth.BearerFmt, In: auth.In, Name: auth.ParamName,
				}
			}
		}
	}
	doc := internalopenapi.GenerateOperations(title, version, operations, schemes)
	for _, route := range routes {
		if route.Internal || route.response.Kind == "" {
			continue
		}
		if doc.Paths[route.Pattern] == nil {
			doc.Paths[route.Pattern] = make(openapi.PathItem)
		}
		method := strings.ToLower(route.Method)
		op := doc.Paths[route.Pattern][method]
		if route.openapi != nil {
			op = cloneOpenAPIOperation(route.openapi)
			doc.Paths[route.Pattern][method] = op
		}
		for _, patch := range route.openapiPatches {
			internalopenapi.ApplyOperationPatch(op, patch)
		}
	}
	return doc
}

// OpenAPIHandler prepares a specification once, outside the API mux.
func (a *API) OpenAPIHandler(title, version string) http.Handler {
	data, err := a.OpenAPIDocument(title, version).JSON()
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) { writeOpenAPICache(w, data, err) },
	)
}

func writeOpenAPICache(w http.ResponseWriter, cache []byte, cacheErr error) {
	if cacheErr != nil {
		http.Error(w, "Failed to generate OpenAPI spec", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(cache)
}
