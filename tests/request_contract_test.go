package aku_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nijaru/aku"
)

type jsonRequest struct {
	Body struct {
		Name string `json:"name"`
	}
}

func jsonRoute() aku.Route {
	return aku.Post("/body", func(context.Context, jsonRequest) (struct{}, error) {
		return struct{}{}, nil
	})
}

func TestTypedBodyRejectsWrongMediaType(t *testing.T) {
	app := mustBuild(t, aku.Config{}, jsonRoute())
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(`{"name":"aku"}`))
	req.Header.Set("Content-Type", "text/plain")
	app.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestTypedBodyRequiredness(t *testing.T) {
	app := mustBuild(t, aku.Config{}, jsonRoute())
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
	app = mustBuild(t, aku.Config{}, aku.Post(
		"/optional-body",
		func(context.Context, optionalRequest) (string, error) {
			return "ok", nil
		},
	))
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
	app := mustBuild(t, aku.Config{MaxBodyBytes: 8}, jsonRoute())
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(`{"name":"too large"}`))
	req.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestStrictJSONRejectsUnknownFields(t *testing.T) {
	app := mustBuild(t, aku.Config{StrictJSON: true}, jsonRoute())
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
	app := mustBuild(t, aku.Config{}, jsonRoute())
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
	app := mustBuild(t, aku.Config{}, jsonRoute())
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
		app := mustBuild(t, aku.Config{MaxBodyBytes: 256}, jsonRoute())
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(recorder, req)
		if recorder.Code < http.StatusOK || recorder.Code > 599 {
			t.Fatalf("unexpected status %d", recorder.Code)
		}
	})
}

func BenchmarkMalformedJSON(b *testing.B) {
	api := mustBuild(b, aku.Config{}, jsonRoute())
	const payload = `{"name":"incomplete"`
	req := httptest.NewRequest("POST", "/body", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	b.ReportAllocs()
	for b.Loop() {
		req.Body = io.NopCloser(strings.NewReader(payload))
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		if rec.Code != 422 {
			b.Fatal(rec.Code)
		}
	}
}
