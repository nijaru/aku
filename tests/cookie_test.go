package aku

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	root "github.com/nijaru/aku"
)

func TestCookieBinding(t *testing.T) {
	type request struct {
		Cookie struct {
			Session string `cookie:"session"`
		}
	}

	app := root.New()
	if err := root.Get(app, "/session", func(_ context.Context, in request) (string, error) {
		return in.Cookie.Session, nil
	}); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/session", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "abc"})
	app.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Body.String(); got != "\"abc\"\n" {
		t.Fatalf("expected cookie value, got %q", got)
	}
}

func TestMissingRequiredCookieIsValidationError(t *testing.T) {
	type request struct {
		Cookie struct {
			Session string `cookie:"session"`
		}
	}

	app := root.New()
	if err := root.Get(app, "/session", func(context.Context, request) (struct{}, error) {
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/session", nil))
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", recorder.Code, recorder.Body.String())
	}
}
