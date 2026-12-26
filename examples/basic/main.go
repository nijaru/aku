package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/nijaru/aku/docs"

	"github.com/nijaru/aku"
)

type Product struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

type CreateProductRequest struct {
	Body struct {
		Name  string  `json:"name" validate:"required"`
		Price float64 `json:"price" validate:"gt=0"`
	}
}

// Explicit validation hook
func (r CreateProductRequest) Validate() error {
	if r.Body.Name == "Forbidden" {
		return errors.New("forbidden name")
	}
	return nil
}

type GetProductRequest struct {
	Path struct {
		ID string `path:"id"`
	}
}

func CreateProduct(ctx context.Context, in CreateProductRequest) (Product, error) {
	return Product{
		ID:    "p_123",
		Name:  in.Body.Name,
		Price: in.Body.Price,
	}, nil
}

func GetProduct(ctx context.Context, in GetProductRequest) (Product, error) {
	return Product{
		ID:    in.Path.ID,
		Name:  "Example Product",
		Price: 99.99,
	}, nil
}

func main() {
	api, err := aku.Build(
		aku.Config{Validator: aku.NewValidator()},
		aku.Post("/products", CreateProduct),
		aku.Get("/products/{id}", GetProduct),
	)
	if err != nil {
		log.Fatal(err)
	}
	app := http.NewServeMux()
	app.Handle("/", api)
	app.Handle("GET /openapi.json", api.OpenAPIHandler("Basic Product API", "1.0.0"))
	app.Handle("GET /docs", docs.SwaggerUIHandler("/openapi.json"))
	fmt.Println("Server running on http://localhost:8080")
	fmt.Println("API Docs available at http://localhost:8080/docs")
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
