package docs

import (
	"crypto/rand"
	"encoding/base64"
	"html/template"
	"net/http"

	"github.com/nijaru/aku"
)

// SwaggerUI registers an endpoint that serves the Swagger UI.
func SwaggerUI(app *aku.App, pattern, specURL string) error {
	return app.HandleHTTP(http.MethodGet, pattern, SwaggerUIHandler(specURL))
}

// RedocUI registers an endpoint that serves the Redoc UI.
func RedocUI(app *aku.App, pattern, specURL string) error {
	return app.HandleHTTP(http.MethodGet, pattern, RedocUIHandler(specURL))
}

// SwaggerUIHandler returns an http.Handler that serves the Swagger UI.
// The specURL is the URL where the OpenAPI JSON is served (e.g., "/openapi.json").
func SwaggerUIHandler(specURL string) http.Handler {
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
func RedocUIHandler(specURL string) http.Handler {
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
