package aku_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nijaru/aku"
)

func TestGroup(t *testing.T) {
	var order []string

	v1 := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "v1")
			next.ServeHTTP(w, r)
		})
	}

	users := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "users")
			next.ServeHTTP(w, r)
		})
	}

	getUser := aku.Get("/{id}", func(ctx context.Context, in struct {
		Path struct {
			ID string `path:"id"`
		}
	},
	) (map[string]string, error) {
		order = append(order, "handler:"+in.Path.ID)
		return map[string]string{"id": in.Path.ID}, nil
	})

	app := mustBuild(t, aku.Config{}, aku.Group("/v1", aku.With(v1,
		aku.Group("/users", aku.With(users, getUser)),
	)))
	req := httptest.NewRequest(http.MethodGet, "/v1/users/123", nil)
	rr := httptest.NewRecorder()

	app.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d", rr.Code)
	}

	expectedOrder := []string{"v1", "users", "handler:123"}
	if len(order) != len(expectedOrder) {
		t.Fatalf("expected order %v, got %v", expectedOrder, order)
	}
	for i, v := range expectedOrder {
		if order[i] != v {
			t.Errorf("at index %d: expected %s, got %s", i, v, order[i])
		}
	}
}

func TestGroupHandleHTTP(t *testing.T) {
	var order []string

	global := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "global")
			next.ServeHTTP(w, r)
		})
	}

	group := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "group")
			next.ServeHTTP(w, r)
		})
	}

	routeMW := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "route")
			next.ServeHTTP(w, r)
		})
	}

	metrics := aku.Handle("GET /metrics",
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "handler")
			w.WriteHeader(http.StatusNoContent)
		}),
		aku.WithMiddleware(routeMW),
		aku.WithStatus(http.StatusNoContent),
	)

	app := global(mustBuild(t, aku.Config{}, aku.Group("/v1", aku.With(group, metrics))))
	req := httptest.NewRequest(http.MethodGet, "/v1/metrics", nil)
	rr := httptest.NewRecorder()

	app.ServeHTTP(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content, got %d", rr.Code)
	}

	expectedOrder := []string{"global", "group", "route", "handler"}
	if len(order) != len(expectedOrder) {
		t.Fatalf("expected order length %d, got %d", len(expectedOrder), len(order))
	}
	for i, v := range expectedOrder {
		if order[i] != v {
			t.Errorf("at index %d: expected %s, got %s", i, v, order[i])
		}
	}
}

func TestGroupSnapshotsChildren(t *testing.T) {
	children := []aku.Route{aku.Handle("GET /ok", http.NotFoundHandler())}
	group := aku.Group("/v1", children...)
	children[0] = aku.Route{}
	mustBuild(t, aku.Config{}, group)
}
