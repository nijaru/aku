package aku

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nijaru/aku/internal/render"
)

// trackingWriter records whether the response was committed and fails
// writes when failWrite is set. It implements http.Flusher.
type trackingWriter struct {
	header    http.Header
	status    int
	wroteHead bool
	body      strings.Builder
	failWrite bool
	writeErr  error
	flushed   bool
}

func newTrackingWriter() *trackingWriter {
	return &trackingWriter{header: make(http.Header), writeErr: errors.New("write failed")}
}

func (w *trackingWriter) Header() http.Header { return w.header }

func (w *trackingWriter) WriteHeader(status int) {
	w.wroteHead = true
	w.status = status
}

func (w *trackingWriter) Write(b []byte) (int, error) {
	if !w.wroteHead {
		w.wroteHead = true
		w.status = http.StatusOK
	}
	if w.failWrite {
		return 0, w.writeErr
	}
	return w.body.Write(b)
}

func (w *trackingWriter) Flush() { w.flushed = true }

var _ http.Flusher = (*trackingWriter)(nil)

func TestWriteJSONResponse_MarshalsBeforeCommitting(t *testing.T) {
	w := newTrackingWriter()
	err := writeJSONResponse(w, http.StatusOK, struct{ Ch chan int }{Ch: make(chan int)})
	if err == nil {
		t.Fatal("expected marshal error")
	}
	if w.wroteHead || w.body.Len() != 0 {
		t.Fatalf(
			"response committed on marshal error: wroteHead=%v body=%q",
			w.wroteHead,
			w.body.String(),
		)
	}
}

func TestRenderJSON_MarshalsBeforeCommitting(t *testing.T) {
	w := newTrackingWriter()
	if err := render.JSON(w, http.StatusCreated, struct{ Fn func() }{}); err == nil {
		t.Fatal("expected marshal error")
	}
	if w.wroteHead || w.body.Len() != 0 {
		t.Fatalf(
			"response committed on marshal error: wroteHead=%v body=%q",
			w.wroteHead,
			w.body.String(),
		)
	}
}

func TestRenderJSON_WritesBody(t *testing.T) {
	w := newTrackingWriter()
	if err := render.JSON(w, http.StatusCreated, map[string]string{"ok": "yes"}); err != nil {
		t.Fatal(err)
	}
	if w.status != http.StatusCreated || w.body.String() != "{\"ok\":\"yes\"}\n" {
		t.Fatalf("got status %d body %q", w.status, w.body.String())
	}
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

type failingCloser struct {
	io.Reader
	closeErr error
}

func (r failingCloser) Close() error { return r.closeErr }

func TestRenderReader_PropagatesCopyAndCloseErrors(t *testing.T) {
	sentinel := errors.New("read failed")
	if err := render.Reader(httptest.NewRecorder(), http.StatusOK, failingReader{sentinel}, "text/plain"); !errors.Is(
		err,
		sentinel,
	) {
		t.Fatalf("expected read error, got %v", err)
	}
	if err := render.Reader(httptest.NewRecorder(), http.StatusOK, failingCloser{strings.NewReader("ok"), errors.New("close failed")}, "text/plain"); err == nil {
		t.Fatal("expected close error")
	}
}

func TestResponsePlanReader_PropagatesError(t *testing.T) {
	plan, err := compileResponse[io.Reader](http.StatusOK, "")
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("read failed")
	if err := plan.write(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), failingReader{sentinel}); !errors.Is(
		err,
		sentinel,
	) {
		t.Fatalf("expected read error, got %v", err)
	}
}

func TestRenderSSE_PropagatesWriteError(t *testing.T) {
	ch := make(chan render.SSEEvent, 1)
	ch <- render.SSEEvent{Data: "hello"}
	close(ch)

	w := newTrackingWriter()
	w.failWrite = true
	err := render.SSE(w, httptest.NewRequest(http.MethodGet, "/events", nil), Events(ch).Send)
	if !errors.Is(err, w.writeErr) {
		t.Fatalf("expected write error, got %v", err)
	}
}

func TestRenderSSE_PropagatesMarshalError(t *testing.T) {
	ch := make(chan render.SSEEvent, 1)
	ch <- render.SSEEvent{Data: func() {}}
	close(ch)

	if err := render.SSE(newTrackingWriter(), httptest.NewRequest(http.MethodGet, "/events", nil), Events(ch).Send); err == nil {
		t.Fatal("expected marshal error")
	}
}

func TestWriteSSEResponse_UnsupportedWriter(t *testing.T) {
	// trackingWriter without Flush would need a distinct type; use a
	// bare writer that does not implement http.Flusher.
	w := &bareWriter{header: make(http.Header)}
	ch := make(chan Event, 1)
	close(ch)
	if err := writeSSEResponse(w, httptest.NewRequest(http.MethodGet, "/events", nil), Events(ch)); !errors.Is(
		err,
		render.ErrStreamingUnsupported,
	) {
		t.Fatalf("expected ErrStreamingUnsupported, got %v", err)
	}
}

type bareWriter struct {
	header http.Header
}

func (w *bareWriter) Header() http.Header { return w.header }
func (w *bareWriter) Write(b []byte) (int, error) {
	return len(b), nil
}
func (w *bareWriter) WriteHeader(int) {}

func TestWriteFailureDoesNotRenderSecondResponse(t *testing.T) {
	w := newTrackingWriter()
	w.failWrite = true
	var observed error
	api, err := Build(
		Config{ObserveError: func(_ context.Context, e error) { observed = e }},
		Get("/", func(context.Context, struct{}) (int, error) { return 1, nil }),
	)
	if err != nil {
		t.Fatal(err)
	}
	api.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if !errors.Is(observed, w.writeErr) || w.status != 200 ||
		w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status=%d headers=%v err=%v", w.status, w.Header(), observed)
	}
}

func TestJSONHandler_MarshalFailureReturns500(t *testing.T) {
	app, err := Build(
		Config{},
		Get("/bad", func(context.Context, struct{}) (struct{ Ch chan int }, error) {
			return struct{ Ch chan int }{Ch: make(chan int)}, nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/bad", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}
}
