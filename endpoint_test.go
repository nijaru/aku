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
	app := aku.New()
	if err := aku.Get(app, "/empty", func(context.Context, struct{}) (aku.NoContent, error) { return aku.NoContent{}, nil }); err != nil {
		t.Fatal(err)
	}
	if err := aku.Get(app, "/redirect", func(context.Context, struct{}) (aku.Redirect, error) { return aku.Redirect{Location: "/empty"}, nil }); err != nil {
		t.Fatal(err)
	}
	if err := aku.Get(app, "/moved", func(context.Context, struct{}) (aku.Redirect, error) { return aku.Redirect{Location: "/empty"}, nil }, aku.WithStatus(http.StatusMovedPermanently)); err != nil {
		t.Fatal(err)
	}
	if err := aku.Get(app, "/reset", func(context.Context, struct{}) (aku.NoContent, error) { return aku.NoContent{}, nil }, aku.WithStatus(http.StatusResetContent)); err != nil {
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
	app := aku.New(aku.WithGlobalMiddleware(middleware.Recover))
	if err := app.HandleHTTP("GET", "/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("partial"))
		panic("failed")
	})); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	defer func() {
		if got := recover(); got != http.ErrAbortHandler || rec.Body.String() != "partial" {
			t.Errorf("panic=%v body=%q", got, rec.Body.String())
		}
	}()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
}
