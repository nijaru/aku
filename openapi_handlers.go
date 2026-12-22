package aku

import (
	"crypto/rand"
	"encoding/base64"
	"html/template"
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
	operations := make([]*contract.Operation, 0, len(a.routes))
	routes := make([]*Route, 0, len(a.routes))
	for _, route := range a.routes {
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

// SwaggerUI registers an endpoint that serves the Swagger UI.
// Registration errors are returned to the caller.
func (a *App) SwaggerUI(pattern, specURL string) error {
	return a.registerHandler("GET "+pattern, a.SwaggerUIHandler(specURL))
}

// RedocUI registers an endpoint that serves the Redoc UI.
// Registration errors are returned to the caller.
func (a *App) RedocUI(pattern, specURL string) error {
	return a.registerHandler("GET "+pattern, a.RedocUIHandler(specURL))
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

// SwaggerUIHandler returns an http.Handler that serves the Swagger UI.
// The specURL is the URL where the OpenAPI JSON is served (e.g., "/openapi.json").
func (a *App) SwaggerUIHandler(specURL string) http.Handler {
	escapedSpecURL := template.JSEscapeString(specURL)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce, err := docsNonce()
		if err != nil {
			http.Error(
				w,
				"failed to initialize documentation security policy",
				http.StatusInternalServerError,
			)
			return
		}
		setDocsCSP(w, nonce, "https://cdnjs.cloudflare.com", "https://cdnjs.cloudflare.com", "")
		html := `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <title>Swagger UI</title>
    <link rel="stylesheet" type="text/css" href="https://cdnjs.cloudflare.com/ajax/libs/swagger-ui/5.32.6/swagger-ui.css" >
    <style nonce="` + nonce + `">
        html { box-sizing: border-box; overflow-y: scroll; }
        *, *:before, *:after { box-sizing: inherit; }
        body { margin: 0; background: #fafafa; }
    </style>
</head>
<body>
    <div id="swagger-ui"></div>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/swagger-ui/5.32.6/swagger-ui-bundle.js" nonce="` + nonce + `"> </script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/swagger-ui/5.32.6/swagger-ui-standalone-preset.js" nonce="` + nonce + `"> </script>
    <script nonce="` + nonce + `">
    window.onload = function() {
      const ui = SwaggerUIBundle({
        url: "` + escapedSpecURL + `",
        dom_id: '#swagger-ui',
        deepLinking: true,
        presets: [
          SwaggerUIBundle.presets.apis,
          SwaggerUIStandalonePreset
        ],
        layout: "StandaloneLayout"
      });
      window.ui = ui;
    };
    </script>
</body>
</html>`
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(html))
	})
}

// RedocUIHandler returns an http.Handler that serves the Redoc UI.
// The specURL is the URL where the OpenAPI JSON is served (e.g., "/openapi.json").
func (a *App) RedocUIHandler(specURL string) http.Handler {
	escapedSpecURL := template.HTMLEscapeString(specURL)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce, err := docsNonce()
		if err != nil {
			http.Error(
				w,
				"failed to initialize documentation security policy",
				http.StatusInternalServerError,
			)
			return
		}
		setDocsCSP(
			w,
			nonce,
			"https://cdn.redoc.ly",
			"https://fonts.googleapis.com",
			"https://fonts.gstatic.com",
		)
		html := `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <title>Redoc</title>
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <link href="https://fonts.googleapis.com/css?family=Montserrat:300,400,700|Roboto:300,400,700" rel="stylesheet">
    <style nonce="` + nonce + `">body { margin: 0; padding: 0; }</style>
</head>
<body>
    <redoc spec-url="` + escapedSpecURL + `"></redoc>
    <script src="https://cdn.redoc.ly/redoc/v2.5.3/bundles/redoc.standalone.js" nonce="` + nonce + `"> </script>
</body>
</html>`
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(html))
	})
}

func docsNonce() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}

func setDocsCSP(w http.ResponseWriter, nonce, scriptSource, styleSource, fontSource string) {
	policy := "default-src 'self'; object-src 'none'; base-uri 'none'; " +
		"script-src 'self' " + scriptSource + " 'nonce-" + nonce + "'; " +
		"style-src 'self' " + styleSource + " 'nonce-" + nonce + "'; " +
		"img-src 'self' data:; connect-src 'self'"
	if fontSource != "" {
		policy += "; font-src 'self' " + fontSource
	}
	w.Header().Set("Content-Security-Policy", policy)
}
