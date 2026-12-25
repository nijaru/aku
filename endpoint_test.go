package aku_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nijaru/aku"
	"github.com/nijaru/aku/middleware"
)

func TestDefaultResponseStatusParity(t *testing.T) {
	app, err := aku.Build(
		aku.Config{},
		aku.Get(
			"/empty",
			func(context.Context, struct{}) (aku.NoContent, error) { return aku.NoContent{}, nil },
		),
		aku.Get(
			"/redirect",
			func(context.Context, struct{}) (aku.Redirect, error) { return aku.Redirect{Location: "/empty"}, nil },
		),
		aku.Get(
			"/moved",
			func(context.Context, struct{}) (aku.Redirect, error) { return aku.Redirect{Location: "/empty"}, nil },
			aku.WithStatus(http.StatusMovedPermanently),
		),
		aku.Get(
			"/reset",
			func(context.Context, struct{}) (aku.NoContent, error) { return aku.NoContent{}, nil },
			aku.WithStatus(http.StatusResetContent),
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	doc := app.OpenAPIDocument("test", "1")
	for _, route := range app.Routes() {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest("GET", route.Pattern, nil))
		if route.Status != rec.Code {
			t.Errorf("%s: metadata %d, response %d", route.Pattern, route.Status, rec.Code)
		}
		if _, ok := doc.Paths[route.Pattern]["get"].Responses["default"]; !ok {
			t.Errorf("%s: missing dynamic OpenAPI response", route.Pattern)
		}
	}
}

func TestRecoveryAbortsPartialResponse(t *testing.T) {
	api, err := aku.Build(
		aku.Config{},
		aku.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("partial"))
			panic("failed")
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	app := middleware.Recover(api)
	rec := httptest.NewRecorder()
	defer func() {
		if got := recover(); got != http.ErrAbortHandler || rec.Body.String() != "partial" {
			t.Errorf("panic=%v body=%q", got, rec.Body.String())
		}
	}()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
}
