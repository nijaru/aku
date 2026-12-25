package aku_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nijaru/aku"
	"github.com/nijaru/aku/problem"
)

func TestReusableDeclarations(t *testing.T) {
	route := aku.Handle(
		"GET /ping",
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }),
	)
	original := mustBuild(t, aku.Config{}, route)
	// Middleware constructors may inspect an existing API while composing a new one.
	calls := 0
	inspect := func(next http.Handler) http.Handler { calls++; _ = original.Routes(); return next }
	if partial, err := aku.Build(aku.Config{}, route, route); err == nil || partial != nil {
		t.Fatalf("conflicting routes published: %v %v", partial, err)
	}
	second := mustBuild(t, aku.Config{}, aku.Group("/v2", aku.With(inspect, route)))
	for _, tc := range []struct {
		api  *aku.API
		path string
		want int
	}{{original, "/ping", 204}, {original, "/v2/ping", 404}, {second, "/v2/ping", 204}, {second, "/ping", 404}} {
		rec := httptest.NewRecorder()
		tc.api.ServeHTTP(rec, httptest.NewRequest("GET", tc.path, nil))
		if rec.Code != tc.want {
			t.Errorf("%s: %d", tc.path, rec.Code)
		}
	}
	if calls != 1 {
		t.Fatalf("middleware built %d times", calls)
	}
}

func TestResponseMetadataDoesNotEscapeMarshalFailure(t *testing.T) {
	api := mustBuild(
		t,
		aku.Config{},
		aku.Get("/", func(context.Context, struct{}) (aku.Response[chan int], error) {
			return aku.Response[chan int]{
				Status: 201,
				Header: http.Header{"Location": {"/created"}, "Set-Cookie": {"session=abc"}},
				Body:   make(chan int),
			}, nil
		}),
	)
	rec := httptest.NewRecorder()
	rec.Header().Set("X-Request-ID", "abc")
	api.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	h := rec.Result().Header
	if rec.Code != 500 || h.Get("Location") != "" || h.Get("Set-Cookie") != "" ||
		h.Get("X-Request-ID") != "abc" {
		t.Fatalf("%d %v", rec.Code, h)
	}
}

func TestDomainErrorMapping(t *testing.T) {
	missing := errors.New("store lookup failed")
	var observed error
	api := mustBuild(
		t,
		aku.Config{
			ObserveError: func(_ context.Context, e error) { observed = e },
			MapError: func(_ context.Context, e error) *problem.Details {
				if errors.Is(e, missing) {
					return problem.NotFound("missing item")
				}
				return nil
			},
		},
		aku.Get("/", func(context.Context, struct{}) (int, error) { return 0, missing }),
	)
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 404 || observed != missing ||
		strings.Contains(rec.Body.String(), missing.Error()) {
		t.Fatalf("%d %v %s", rec.Code, observed, rec.Body)
	}
}

func BenchmarkBuild(b *testing.B) {
	for _, n := range []int{10, 100, 1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			routes := make([]aku.Route, n)
			for i := range routes {
				routes[i] = aku.Get(fmt.Sprintf("/resources/%d/{id}", i), benchHandler)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := aku.Build(aku.Config{}, routes...); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkBindValidate(b *testing.B) {
	type item struct {
		Name  string `json:"name"  validate:"required,min=3"`
		Count int    `json:"count" validate:"gt=0"`
	}
	type input struct {
		ID      int   `path:"id"`
		Preview *bool `          query:"preview"`
		Item    item  `                          body:""`
	}
	api := mustBuild(
		b,
		aku.Config{Validator: aku.NewValidator()},
		aku.Post(
			"/items/{id}",
			func(_ context.Context, in input) (item, error) { return in.Item, nil },
		),
	)
	const payload = `{"name":"coffee","count":4}`
	req := httptest.NewRequest("POST", "/items/123?preview=true", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	check := httptest.NewRecorder()
	api.ServeHTTP(check, req)
	if check.Code != 200 || strings.TrimSpace(check.Body.String()) != payload {
		b.Fatalf("unexpected response: %d %s", check.Code, check.Body.String())
	}
	w := newBenchmarkResponseWriter()
	body := strings.NewReader(payload)
	reader := io.NopCloser(body)
	b.ReportAllocs()
	for b.Loop() {
		body.Reset(payload)
		req.Body = reader
		w.reset()
		api.ServeHTTP(w, req)
		if w.status != 200 {
			b.Fatal(w.status)
		}
	}
}
