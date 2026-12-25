package serverutil

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func startRequest(
	t *testing.T,
	srv *http.Server,
	timeout time.Duration,
) (context.CancelFunc, <-chan error, net.Listener, io.ReadCloser) {
	t.Helper()
	ln := listen(t)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, srv, ln, timeout) }()
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %s", resp.Status)
	}
	return cancel, done, ln, resp.Body
}

func awaitServe(t *testing.T, done <-chan error, want error) {
	t.Helper()
	select {
	case err := <-done:
		if !errors.Is(err, want) {
			t.Fatalf("Serve returned %v, want %v", err, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return")
	}
}

func TestServeGracefulShutdown(t *testing.T) {
	release := make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		select {
		case <-release:
			_, _ = io.WriteString(w, "done")
		case <-r.Context().Done():
		}
	})}
	stopping := make(chan struct{})
	srv.RegisterOnShutdown(func() { close(stopping) })
	cancel, done, ln, body := startRequest(t, srv, 5*time.Second)
	cancel()
	select {
	case <-stopping:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not start")
	}
	select {
	case err := <-done:
		t.Fatalf("Serve returned before handler finished: %v", err)
	default:
	}
	close(release)
	data, err := io.ReadAll(body)
	if err != nil || string(data) != "done" {
		t.Fatalf("response = %q, err = %v", data, err)
	}
	awaitServe(t, done, nil)
	if conn, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second); err == nil {
		_ = conn.Close()
		t.Fatal("listener still open")
	}
}

func TestServeForceClose(t *testing.T) {
	for _, timeout := range []time.Duration{50 * time.Millisecond, 0, -time.Second} {
		t.Run(timeout.String(), func(t *testing.T) {
			closed := make(chan struct{})
			srv := &http.Server{
				Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.(http.Flusher).Flush()
					<-r.Context().Done()
					close(closed)
				}),
			}
			cancel, done, _, _ := startRequest(t, srv, timeout)
			cancel()
			var want error
			if timeout > 0 {
				want = context.DeadlineExceeded
			}
			awaitServe(t, done, want)
			select {
			case <-closed:
			case <-time.After(time.Second):
				t.Fatal("request context not canceled")
			}
		})
	}
}

func TestServeCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Serve(ctx, &http.Server{}, listen(t), time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestServeClosedListener(t *testing.T) {
	ln := listen(t)
	_ = ln.Close()
	if err := Serve(t.Context(), &http.Server{}, ln, time.Second); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Serve returned %v, want net.ErrClosed", err)
	}
}

func TestServeRejectsNilArguments(t *testing.T) {
	ln := listen(t)
	srv := &http.Server{}
	//lint:ignore SA1012 Exercise rejection of an invalid context before taking ownership of ln.
	if Serve(nil, srv, ln, 0) == nil {
		t.Error("accepted nil context")
	}
	if Serve(t.Context(), nil, ln, 0) == nil {
		t.Error("accepted nil server")
	}
	if Serve(t.Context(), srv, nil, 0) == nil {
		t.Error("accepted nil listener")
	}
}
