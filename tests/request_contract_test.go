package aku

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	root "github.com/nijaru/aku"
)

type jsonRequest struct {
	Body struct {
		Name string `json:"name"`
	}
}

func registerJSONRoute(t *testing.T, app *root.App) {
	t.Helper()
	if err := root.Post(app, "/body", func(context.Context, jsonRequest) (struct{}, error) {
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTypedBodyRejectsWrongMediaType(t *testing.T) {
	app := root.New()
	registerJSONRoute(t, app)
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(`{"name":"aku"}`))
	req.Header.Set("Content-Type", "text/plain")
	app.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestTypedBodyRequiredness(t *testing.T) {
	app := root.New()
	registerJSONRoute(t, app)
	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/body", nil))
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf(
			"expected missing required body to return 422, got %d: %s",
			recorder.Code,
			recorder.Body.String(),
		)
	}

	type optionalRequest struct {
		Body *struct {
			Name string `json:"name"`
		} `aku:"optional"`
	}
	if err := root.Post(
		app,
		"/optional-body",
		func(context.Context, optionalRequest) (string, error) {
			return "ok", nil
		},
	); err != nil {
		t.Fatal(err)
	}
	recorder = httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/optional-body", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf(
			"expected missing optional body to return 200, got %d: %s",
			recorder.Code,
			recorder.Body.String(),
		)
	}
}

func TestTypedBodyRejectsOversizedRequest(t *testing.T) {
	app := root.New(root.WithMaxBodyBytes(8))
	registerJSONRoute(t, app)
	app.MaxBodyBytes = 1 << 20
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(`{"name":"too large"}`))
	req.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestStrictJSONRejectsUnknownFields(t *testing.T) {
	app := root.New(root.WithStrictJSON())
	registerJSONRoute(t, app)
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodPost,
		"/body",
		strings.NewReader(`{"name":"aku","extra":true}`),
	)
	req.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestTypedBodyRejectsTrailingJSONValue(t *testing.T) {
	app := root.New()
	registerJSONRoute(t, app)
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodPost,
		"/body",
		strings.NewReader(`{"name":"aku"} {"name":"again"}`),
	)
	req.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestTypedBodyAcceptsJSONSuffixMediaType(t *testing.T) {
	app := root.New()
	registerJSONRoute(t, app)
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(`{"name":"aku"}`))
	req.Header.Set("Content-Type", "application/problem+json")
	app.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func FuzzTypedBodyDoesNotPanic(f *testing.F) {
	f.Add(`{"name":"aku"}`)
	f.Add(`{"name":"aku"} {"name":"again"}`)
	f.Fuzz(func(t *testing.T, payload string) {
		app := root.New(root.WithMaxBodyBytes(256))
		registerJSONRoute(t, app)
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(recorder, req)
		if recorder.Code < http.StatusOK || recorder.Code > 599 {
			t.Fatalf("unexpected status %d", recorder.Code)
		}
	})
}
