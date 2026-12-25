package aku_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nijaru/aku"
)

func TestStream_Reader(t *testing.T) {
	app := mustBuild(t, aku.Config{},
		aku.Get("/stream", func(ctx context.Context, in any) (io.Reader, error) {
			return strings.NewReader("hello world"), nil
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/stream", nil)
	rr := httptest.NewRecorder()

	app.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d", rr.Code)
	}

	if rr.Body.String() != "hello world" {
		t.Errorf("expected 'hello world', got %q", rr.Body.String())
	}

	// Default content type for io.Reader should probably be application/octet-stream
	// unless we find a better way.
	if rr.Header().Get("Content-Type") != "application/octet-stream" {
		t.Errorf("expected application/octet-stream, got %q", rr.Header().Get("Content-Type"))
	}
}

func TestStream_NilReaderReturnsProblem(t *testing.T) {
	app := mustBuild(t, aku.Config{},
		aku.Get("/stream", func(ctx context.Context, in any) (*bytes.Reader, error) {
			return nil, nil
		}),
	)

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stream", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected nil reader to produce 500, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestStream_StreamType(t *testing.T) {
	app := mustBuild(t, aku.Config{},
		aku.Get("/stream-type", func(ctx context.Context, in any) (aku.Stream, error) {
			return aku.Stream{
				Reader:      strings.NewReader("hello text"),
				ContentType: "text/plain",
			}, nil
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/stream-type", nil)
	rr := httptest.NewRecorder()

	app.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d", rr.Code)
	}

	if rr.Header().Get("Content-Type") != "text/plain" {
		t.Errorf("expected text/plain, got %q", rr.Header().Get("Content-Type"))
	}

	if rr.Body.String() != "hello text" {
		t.Errorf("expected 'hello text', got %q", rr.Body.String())
	}
}

func TestStream_PointerStreamType(t *testing.T) {
	app := mustBuild(t, aku.Config{},
		aku.Get("/stream-type", func(ctx context.Context, in any) (*aku.Stream, error) {
			return &aku.Stream{
				Reader:      strings.NewReader("hello pointer stream"),
				ContentType: "text/plain",
			}, nil
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/stream-type", nil)
	rr := httptest.NewRecorder()

	app.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d", rr.Code)
	}
	if rr.Header().Get("Content-Type") != "text/plain" {
		t.Errorf("expected text/plain, got %q", rr.Header().Get("Content-Type"))
	}
	if rr.Body.String() != "hello pointer stream" {
		t.Errorf("expected pointer stream body, got %q", rr.Body.String())
	}
}

func TestStream_NilReaderReturnsServerError(t *testing.T) {
	app := mustBuild(t, aku.Config{},
		aku.Get("/stream", func(ctx context.Context, in struct{}) (aku.Stream, error) {
			return aku.Stream{}, nil
		}),
	)

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stream", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for nil stream reader, got %d", rec.Code)
	}
}

func TestStream_SSE(t *testing.T) {
	app := mustBuild(t, aku.Config{},
		aku.Get("/events", func(ctx context.Context, in any) (aku.SSE, error) {
			ch := make(chan aku.Event, 2)
			ch <- aku.Event{Data: "hello"}
			ch <- aku.Event{Data: "world"}
			close(ch)
			return aku.Events(ch), nil
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/events", nil)
	rr := httptest.NewRecorder()

	app.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d", rr.Code)
	}

	if rr.Header().Get("Content-Type") != "text/event-stream" {
		t.Errorf("expected text/event-stream, got %q", rr.Header().Get("Content-Type"))
	}

	expected := "data: hello\n\ndata: world\n\n"
	if rr.Body.String() != expected {
		t.Errorf("expected %q, got %q", expected, rr.Body.String())
	}
}

func TestStream_PointerSSE(t *testing.T) {
	app := mustBuild(t, aku.Config{},
		aku.Get("/events", func(ctx context.Context, in any) (*aku.SSE, error) {
			ch := make(chan aku.Event, 1)
			ch <- aku.Event{Data: "pointer"}
			close(ch)
			stream := aku.Events(ch)
			return &stream, nil
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/events", nil)
	rr := httptest.NewRecorder()

	app.ServeHTTP(rr, req)

	expected := "data: pointer\n\n"
	if rr.Body.String() != expected {
		t.Errorf("expected %q, got %q", expected, rr.Body.String())
	}
}

func TestStream_NilEventsReturnsServerError(t *testing.T) {
	app := mustBuild(t, aku.Config{},
		aku.Get("/events", func(ctx context.Context, in struct{}) (aku.SSE, error) {
			return aku.SSE{}, nil
		}),
	)

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/events", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for nil SSE events, got %d", rec.Code)
	}
}

func TestStream_SSEMultilineData(t *testing.T) {
	app := mustBuild(t, aku.Config{},
		aku.Get("/events", func(ctx context.Context, in any) (aku.SSE, error) {
			ch := make(chan aku.Event, 1)
			ch <- aku.Event{ID: "a\nb", Event: "message", Data: "hello\nworld"}
			close(ch)
			return aku.Events(ch), nil
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/events", nil)
	rr := httptest.NewRecorder()

	app.ServeHTTP(rr, req)

	expected := "id: ab\nevent: message\ndata: hello\ndata: world\n\n"
	if rr.Body.String() != expected {
		t.Errorf("expected %q, got %q", expected, rr.Body.String())
	}
}
