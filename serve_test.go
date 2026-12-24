package aku

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func startServe(t *testing.T, app *App) (context.CancelFunc, chan error, net.Listener) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- app.Serve(ctx, listener)
	}()
	return cancel, errCh, listener
}

func waitServing(t *testing.T, listener net.Listener) {
	t.Helper()
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get("http://" + listener.Addr().String() + "/ping")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server on %s did not start serving", listener.Addr())
}

func awaitServe(t *testing.T, errCh chan error, want error) {
	t.Helper()
	select {
	case err := <-errCh:
		if want == nil {
			if err != nil {
				t.Fatalf("Serve returned %v, want nil", err)
			}
		} else if !errors.Is(err, want) {
			t.Fatalf("Serve returned %v, want error wrapping %v", err, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return within 2s")
	}
}

func TestServeServesAndShutsDownOnCancel(t *testing.T) {
	app := New()
	if err := app.HandleHTTP(http.MethodGet, "/ping", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("pong"))
	})); err != nil {
		t.Fatalf("HandleHTTP: %v", err)
	}

	cancel, errCh, listener := startServe(t, app)
	waitServing(t, listener)
	cancel()
	awaitServe(t, errCh, nil)

	if _, err := (&http.Client{Timeout: time.Second}).Get("http://" + listener.Addr().String() + "/ping"); err == nil {
		t.Fatal("expected connection failure after Serve returned")
	}
}

func TestServeFreezesRegistration(t *testing.T) {
	app := New()
	if err := app.HandleHTTP(http.MethodGet, "/ping", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); err != nil {
		t.Fatalf("HandleHTTP: %v", err)
	}

	cancel, errCh, listener := startServe(t, app)
	waitServing(t, listener)

	if err := Get(app, "/late", func(context.Context, struct{}) (struct{}, error) {
		return struct{}{}, nil
	}); !errors.Is(err, ErrAppFrozen) {
		t.Fatalf("typed registration after Serve: got %v, want ErrAppFrozen", err)
	}
	if err := app.HandleHTTP(http.MethodGet, "/late-raw", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); !errors.Is(err, ErrAppFrozen) {
		t.Fatalf("raw registration after Serve: got %v, want ErrAppFrozen", err)
	}
	func() {
		defer func() {
			if recovered := recover(); !errors.Is(recovered.(error), ErrAppFrozen) {
				t.Fatalf("Use after Serve: recovered %v, want ErrAppFrozen panic", recovered)
			}
		}()
		app.Use(func(next http.Handler) http.Handler { return next })
		t.Fatal("Use after Serve did not panic")
	}()

	cancel()
	awaitServe(t, errCh, nil)
}

func TestServeGracefulShutdownWaitsForHandler(t *testing.T) {
	app := New(WithShutdownTimeout(5 * time.Second))
	entered := make(chan struct{})
	release := make(chan struct{})
	if err := app.HandleHTTP(http.MethodGet, "/slow", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		_, _ = w.Write([]byte("done"))
	})); err != nil {
		t.Fatalf("HandleHTTP: %v", err)
	}

	cancel, errCh, listener := startServe(t, app)
	respCh := make(chan *http.Response, 1)
	go func() {
		resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + listener.Addr().String() + "/slow")
		if err != nil {
			respCh <- nil
			return
		}
		respCh <- resp
	}()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not start")
	}
	cancel()

	select {
	case err := <-errCh:
		t.Fatalf("Serve returned %v before in-flight handler finished", err)
	case <-time.After(200 * time.Millisecond):
	}

	close(release)
	select {
	case resp := <-respCh:
		if resp == nil {
			t.Fatal("request failed")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("slow response status = %d, want 200", resp.StatusCode)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("request did not complete")
	}
	awaitServe(t, errCh, nil)
}

func TestServeForceClosesOnShutdownTimeout(t *testing.T) {
	app := New(WithShutdownTimeout(50 * time.Millisecond))
	entered := make(chan struct{})
	if err := app.HandleHTTP(http.MethodGet, "/hang", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done() // unblocked only when the connection is force-closed
	})); err != nil {
		t.Fatalf("HandleHTTP: %v", err)
	}

	cancel, errCh, listener := startServe(t, app)
	go func() {
		resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + listener.Addr().String() + "/hang")
		if err == nil {
			_ = resp.Body.Close()
		}
	}()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not start")
	}
	cancel()
	awaitServe(t, errCh, context.DeadlineExceeded)
}

func TestServeCancelledContextShutsDown(t *testing.T) {
	app := New(WithShutdownTimeout(100 * time.Millisecond))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := app.Serve(ctx, listener); err != nil {
		t.Fatalf("Serve with cancelled context: %v, want nil", err)
	}
}

func TestServeClosedListenerReturnsError(t *testing.T) {
	app := New()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	_ = listener.Close()
	if err := app.Serve(context.Background(), listener); err == nil {
		t.Fatal("Serve on closed listener: got nil, want error")
	}
}

func TestServeRejectsNilArguments(t *testing.T) {
	if err := New().Serve(nil, nil); err == nil {
		t.Fatal("Serve(nil, nil): got nil, want error")
	}
	if err := New().Serve(context.Background(), nil); err == nil {
		t.Fatal("Serve(ctx, nil): got nil, want error")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = listener.Close() }()
	if err := New().Serve(nil, listener); err == nil {
		t.Fatal("Serve(nil, listener): got nil, want error")
	}
	// Rejected calls must not freeze the app.
	app := New()
	_ = app.Serve(context.Background(), nil)
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	app.ServeHTTP(httptest.NewRecorder(), req)
	if err := app.HandleHTTP(http.MethodGet, "/ping", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); err != nil {
		t.Fatalf("registration after rejected Serve: %v", err)
	}
}

func TestRunFailedListenDoesNotFreeze(t *testing.T) {
	app := New()
	if err := app.Run("127.0.0.1:99999"); err == nil {
		t.Fatal("expected listen error")
	}
	if err := app.HandleHTTP(http.MethodGet, "/ok", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})); err != nil {
		t.Fatalf("registration after failed Run should not freeze: %v", err)
	}
}

func TestNilGlobalMiddlewareSkipped(t *testing.T) {
	app := New(WithGlobalMiddleware(nil, func(next http.Handler) http.Handler { return next }))
	app.Use(nil)
	if err := app.Build(); err != nil {
		t.Fatalf("Build with nil middleware should succeed: %v", err)
	}
}
