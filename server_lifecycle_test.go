package aku

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunFreezesRegistration(t *testing.T) {
	app := New()
	if err := app.Build(); err != nil {
		t.Fatalf("Build: %v", err)
	}

	if err := Get(app, "/late", func(context.Context, struct{}) (struct{}, error) {
		return struct{}{}, nil
	}); !errors.Is(err, ErrAppFrozen) {
		t.Fatalf("expected late typed registration to return ErrAppFrozen, got %v", err)
	}
	if err := app.HandleHTTP(
		http.MethodGet,
		"/late-raw",
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
	); !errors.Is(
		err,
		ErrAppFrozen,
	) {
		t.Fatalf("expected late raw registration to return ErrAppFrozen, got %v", err)
	}
}

func TestServeHTTPKeepsCallerOwnedCompositionOpen(t *testing.T) {
	app := New()
	first := httptest.NewRecorder()
	app.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/before", nil))

	if err := Get(app, "/after", func(context.Context, struct{}) (string, error) {
		return "ok", nil
	}); err != nil {
		t.Fatalf(
			"caller-owned http.Server composition should allow setup after an earlier probe: %v",
			err,
		)
	}
	second := httptest.NewRecorder()
	app.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/after", nil))
	if second.Code != http.StatusOK || second.Body.String() != "\"ok\"\n" {
		t.Fatalf("unexpected late route response: %d %q", second.Code, second.Body.String())
	}
}
