package aku

import (
	"context"
	"net/http"
	"testing"

	"github.com/nijaru/aku"
)

type documentedResponse struct {
	Status   int         `status:""`
	Location string      `          header:"Location"`
	Session  http.Cookie `                            cookie:""`
	Body     aku.HTML    `                                      body:""`
}

func TestOpenAPIProjectsCompiledResponsePlan(t *testing.T) {
	app, err := aku.Build(aku.Config{},
		aku.Get("/items", func(context.Context, struct{}) (documentedResponse, error) {
			return documentedResponse{
				Status:   http.StatusCreated,
				Location: "/items/1",
				Session:  http.Cookie{Name: "session", Value: "new"},
				Body:     "<h1>created</h1>",
			}, nil
		}, aku.WithStatus(http.StatusCreated)),
	)
	if err != nil {
		t.Fatal(err)
	}

	doc := app.OpenAPIDocument("Items API", "1.0.0")
	operation := doc.Paths["/items"]["get"]
	response, ok := operation.Responses["default"]
	if !ok {
		t.Fatalf("expected dynamic default response, got %+v", operation.Responses)
	}
	media, ok := response.Content["text/html"]
	if !ok || media.Schema.Type != "string" {
		t.Fatalf("expected text/html string response, got %+v", response.Content)
	}
	if response.Headers["Location"].Schema.Type != "string" {
		t.Fatalf("expected Location header, got %+v", response.Headers)
	}
	if response.Headers["Set-Cookie"].Schema.Type != "string" {
		t.Fatalf("expected Set-Cookie header, got %+v", response.Headers)
	}
	if _, ok := operation.Responses["422"].Content["application/problem+json"]; !ok {
		t.Fatalf(
			"expected standard validation problem response, got %+v",
			operation.Responses["422"],
		)
	}
}

func TestOpenAPIProjectsBodyRequirednessAndCookies(t *testing.T) {
	type requiredRequest struct {
		Body struct {
			Name string `json:"name"`
		}
		Cookie struct {
			Session string `cookie:"session"`
		}
	}
	type optionalRequest struct {
		Body *struct {
			Name string `json:"name"`
		} `aku:"optional"`
	}

	app, err := aku.Build(aku.Config{},
		aku.Post("/required", func(context.Context, requiredRequest) (struct{}, error) {
			return struct{}{}, nil
		}),
		aku.Post("/optional", func(context.Context, optionalRequest) (struct{}, error) {
			return struct{}{}, nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	doc := app.OpenAPIDocument("Requests API", "1.0.0")
	if !doc.Paths["/required"]["post"].RequestBody.Required {
		t.Fatal("expected value body to be documented as required")
	}
	if doc.Paths["/optional"]["post"].RequestBody.Required {
		t.Fatal("expected optional pointer body to be documented as optional")
	}
	parameters := doc.Paths["/required"]["post"].Parameters
	if len(parameters) != 1 || parameters[0].In != "cookie" || parameters[0].Name != "session" {
		t.Fatalf("expected cookie parameter, got %+v", parameters)
	}
}
