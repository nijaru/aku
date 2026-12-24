package aku

import (
	"net/http"
	"strings"
	"sync"

	"github.com/nijaru/aku/internal/contract"
	internalopenapi "github.com/nijaru/aku/internal/openapi"
	"github.com/nijaru/aku/openapi"
)

// OpenAPIDocument generates an OpenAPI 3.0 document for the application.
func (a *App) OpenAPIDocument(title, version string) *openapi.Document {
	a.mu.RLock()
	operations := make([]*contract.Operation, 0, len(a.endpoints))
	routes := make([]*Route, 0, len(a.endpoints))
	for _, route := range a.routeSnapshots() {
		clone := cloneRoute(route)
		routes = append(routes, clone)
		if route.response.Kind != "" {
			operations = append(operations, clone.operation())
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
	a.mu.RUnlock()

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

// OpenAPI registers an endpoint that serves the OpenAPI JSON specification.
// Registration errors are returned to the caller.
func (a *App) OpenAPI(pattern, title, version string) error {
	return a.registerHandler("GET "+pattern, a.OpenAPIHandler(title, version))
}

// OpenAPIHandler returns an http.Handler that serves the OpenAPI JSON specification.
func (a *App) OpenAPIHandler(title, version string) http.Handler {
	var cacheMu sync.RWMutex
	var (
		cache        []byte
		cacheErr     error
		cacheVersion uint64
		cacheValid   bool
	)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.RLock()
		versionNumber := a.openapiVersion
		a.mu.RUnlock()

		cacheMu.RLock()
		if cacheValid && cacheVersion == versionNumber {
			cached, cachedErr := cache, cacheErr
			cacheMu.RUnlock()
			writeOpenAPICache(w, cached, cachedErr)
			return
		}
		cacheMu.RUnlock()

		doc := a.OpenAPIDocument(title, version)
		generated, generatedErr := doc.JSON()

		a.mu.RLock()
		currentVersion := a.openapiVersion
		a.mu.RUnlock()
		if currentVersion == versionNumber {
			cacheMu.Lock()
			cache = generated
			cacheErr = generatedErr
			cacheVersion = versionNumber
			cacheValid = true
			cacheMu.Unlock()
		}

		writeOpenAPICache(w, generated, generatedErr)
	})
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
