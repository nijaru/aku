package aku_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nijaru/aku"
)

func TestDeclarationOwnsOptions(t *testing.T) {
	block := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) })
	}
	pass := func(h http.Handler) http.Handler { return h }
	mw := []func(http.Handler) http.Handler{block}
	opts := []aku.RouteOption{aku.WithMiddleware(mw...)}
	raw := aku.Handle("GET /raw", http.NotFoundHandler(), opts...)
	typed := aku.Get(
		"/typed",
		func(context.Context, struct{}) (string, error) { return "ok", nil },
		opts...)
	mw[0] = pass
	opts[0] = aku.WithSummary("changed")
	api := mustBuild(t, aku.Config{}, raw, typed)
	for _, path := range []string{"/raw", "/typed"} {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 403 {
			t.Errorf("%s: got %d", path, w.Code)
		}
	}
}

func TestNestedQueryPointerDepth(t *testing.T) {
	type filter struct {
		ID int `query:"id"`
	}
	type input struct {
		Filter **filter `query:"filter"`
	}
	api := mustBuild(
		t,
		aku.Config{},
		aku.Get(
			"/",
			func(_ context.Context, in input) (int, error) { return (*in.Filter).ID, nil },
		),
	)
	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest("GET", "/?filter[id]=42", nil))
	if w.Code != 200 || w.Body.String() != "42\n" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestDynamicResponseStatus(t *testing.T) {
	for _, status := range []int{199, 600, 204, 304} {
		api := mustBuild(
			t,
			aku.Config{},
			aku.Get("/", func(context.Context, struct{}) (aku.Response[string], error) {
				return aku.Response[string]{
					Status: status,
					Header: http.Header{"Location": {"/ok"}},
					Body:   "ignored",
				}, nil
			}),
		)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if status == 199 || status == 600 {
			if w.Code != 500 || w.Header().Get("Location") != "" {
				t.Errorf("invalid %d: %d %v", status, w.Code, w.Header())
			}
		} else if w.Code != status || w.Body.Len() != 0 || w.Header().Get("Location") != "/ok" {
			t.Errorf("%d: %d %v %s", status, w.Code, w.Header(), w.Body.String())
		}
	}
}

func FuzzNestedQuery(f *testing.F) {
	f.Add("filter[id]=42")
	f.Add("filter[id]=%zz")
	f.Add("filter[other]=0")
	type filter struct {
		ID int `query:"id"`
	}
	type input struct {
		Filter **filter `query:"filter"`
	}
	api := mustBuild(
		f,
		aku.Config{StrictQuery: true},
		aku.Get("/", func(context.Context, input) (string, error) { return "ok", nil }),
	)
	f.Fuzz(func(t *testing.T, query string) {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.RawQuery = query
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != 200 && w.Code != 422 {
			t.Fatal(w.Code, w.Body.String())
		}
	})
}
