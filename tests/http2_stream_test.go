package aku_test

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nijaru/aku"
	"github.com/nijaru/aku/compress"
	"github.com/nijaru/aku/middleware"
)

func TestHTTP2StreamLifecycle(t *testing.T) {
	started := make(chan struct{}, 2)
	stopped := make(chan struct{}, 2)
	api := mustBuild(
		t,
		aku.Config{},
		aku.Get("/events", func(context.Context, struct{}) (aku.SSE, error) {
			return aku.SSE{Send: func(ctx context.Context, emit func(aku.Event) error) error {
				started <- struct{}{}
				defer func() { stopped <- struct{}{} }()
				if err := emit(aku.Event{Data: "ready"}); err != nil {
					return err
				}
				<-ctx.Done()
				return ctx.Err()
			}}, nil
		}),
	)
	srv := httptest.NewUnstartedServer(middleware.Recover(compress.Handler(api)))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 5 * time.Second
	get := func(accept string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "GET", srv.URL+"/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept-Encoding", accept)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.ProtoMajor != 2 {
			res.Body.Close()
			t.Fatal(res.Proto)
		}
		return res
	}
	res := get("br")
	defer res.Body.Close()
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	if err != nil || line != "data: ready\n" {
		t.Fatalf("first event: %q %v", line, err)
	}
	res.Body.Close()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("producer outlived canceled HTTP/2 stream")
	}
	<-started
	res = get("*;q=0")
	defer res.Body.Close()
	if res.StatusCode != 406 {
		t.Fatal(res.Status)
	}
	if n, err := io.Copy(io.Discard, res.Body); n != 0 || err != nil {
		t.Fatalf("406 body: %d bytes, %v", n, err)
	}
	if len(started) != 0 {
		t.Fatal("producer started after 406")
	}
}
