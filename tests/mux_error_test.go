package aku_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nijaru/aku"
	"github.com/nijaru/aku/problem"
)

func TestApp_MuxErrors(t *testing.T) {
	app := mustBuild(
		t,
		aku.Config{},
		aku.Post("/only-post", func(context.Context, struct{}) (string, error) {
			return "ok", nil
		}),
	)
	for _, tc := range []struct {
		path        string
		status      int
		body, allow string
	}{
		{"/non-existent", http.StatusNotFound, "404 page not found\n", ""},
		{"/only-post", http.StatusMethodNotAllowed, "Method Not Allowed\n", "POST"},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if w.Code != tc.status || w.Body.String() != tc.body {
				t.Errorf("got %d %q, want %d %q", w.Code, w.Body.String(), tc.status, tc.body)
			}
			if got := w.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
				t.Errorf("expected plain text, got %q", got)
			}
			if got := w.Header().Get("Allow"); got != tc.allow {
				t.Errorf("Allow = %q, want %q", got, tc.allow)
			}
		})
	}
}

func TestApp_Custom404(t *testing.T) {
	app := mustBuild(
		t,
		aku.Config{},
		aku.Get("/custom-404", func(context.Context, struct{}) (string, error) {
			return "", problem.Problemf(http.StatusNotFound, "Custom 404", "This is a custom 404")
		}),
	)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/custom-404", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
	var prob problem.Details
	if err := json.NewDecoder(w.Body).Decode(&prob); err != nil {
		t.Fatal(err)
	}
	if prob.Title != "Custom 404" {
		t.Errorf("Expected custom problem title, got %q", prob.Title)
	}
}

func TestApp_PreservesCustomServeMuxLike404(t *testing.T) {
	app := mustBuild(
		t,
		aku.Config{},
		aku.Handle(
			"GET /custom-text-404",
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte("404 page not found\n"))
			}),
		),
	)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/custom-text-404", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d", w.Code)
	}
	if w.Body.String() != "404 page not found\n" {
		t.Fatalf("expected custom body to be preserved, got %q", w.Body.String())
	}
}
