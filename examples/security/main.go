package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/nijaru/aku/docs"

	"github.com/nijaru/aku"
	"github.com/nijaru/aku/auth"
)

type SecureResponse struct {
	Message string `json:"message"`
}

func SecureHandler(ctx context.Context, _ struct{}) (SecureResponse, error) {
	return SecureResponse{Message: "You are authorized!"}, nil
}

func main() {
	api, err := aku.Build(
		aku.Config{
			SecuritySchemes: map[string]aku.SecurityScheme{
				"BearerAuth": {Type: "http", Scheme: "bearer", BearerFormat: "JWT"},
			},
		},
		// This checks credential shape only. Add verification and authorization in production.
		aku.Get(
			"/secure",
			SecureHandler,
			aku.WithMiddleware(auth.RequireBearer()),
			aku.WithSecurityName("BearerAuth"),
			aku.WithSummary("A secure endpoint"),
			aku.WithTag("Authentication"),
		),
	)
	if err != nil {
		log.Fatal(err)
	}
	app := http.NewServeMux()
	app.Handle("/", api)
	app.Handle("GET /openapi.json", api.OpenAPIHandler("Secure API", "1.0.0"))
	app.Handle("GET /docs", docs.SwaggerUIHandler("/openapi.json"))
	fmt.Println("Server running on http://localhost:8080")
	fmt.Println("Check the documentation for security requirements at http://localhost:8080/docs")
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           app,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}
