package compress_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/nijaru/aku/compress"
	"github.com/nijaru/brotli"
)

func TestWireResponse(t *testing.T) {
	body := strings.Repeat("abcdef", 1<<15)
	server := httptest.NewServer(
		compress.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			w.Header().Add("Vary", "Origin")
			switch r.URL.Path {
			case "/protected":
				w.Header().Set("Cache-Control", "public, no-transform")
			case "/partial":
				w.WriteHeader(http.StatusPartialContent)
			case "/range":
				w.Header().Set("Content-Range", "bytes 0-196607/200000")
				w.WriteHeader(http.StatusPartialContent)
			case "/encoded":
				w.Header().Add("Vary", "Cookie, accept-encoding")
				w.WriteHeader(http.StatusCreated)
			}
			io.WriteString(w, body[:500])
			if r.URL.Path == "/flush" {
				w.(http.Flusher).Flush()
			}
			io.WriteString(w, body[500:1024])
			if r.URL.Path == "/stream" {
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Error(err)
				}
			}
			io.WriteString(w, body[1024:])
		})),
	)
	defer server.Close()
	for _, tc := range []struct {
		path, accept string
		status       int
		encoding     string
	}{
		{"/encoded", "br", 201, "br"},
		{"/stream", "br", 200, "br"},
		{"/protected", "br", 200, ""},
		{"/partial", "br", 206, ""},
		{"/range", "br", 206, ""},
		{"/flush", "br", 200, ""},
		{"/plain", "identity", 200, ""},
		{"/partial", "gzip", 206, ""},
		{"/partial", "zstd", 206, ""},
	} {
		t.Run(tc.accept+tc.path, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, server.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Accept-Encoding", tc.accept)
			res, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tc.status || res.Header.Get("Content-Encoding") != tc.encoding {
				t.Fatalf("%s: %v", res.Status, res.Header)
			}
			vary := strings.ToLower(strings.Join(res.Header.Values("Vary"), ","))
			if !strings.Contains(vary, "origin") || strings.Count(vary, "accept-encoding") != 1 {
				t.Fatalf("Vary: %s", vary)
			}
			var src io.Reader = res.Body
			if tc.encoding == "br" {
				if res.ContentLength == int64(len(body)) {
					t.Fatal("stale Content-Length")
				}
				br := brotli.GetReader(res.Body)
				defer brotli.PutReader(br)
				src = br
			} else if res.ContentLength != int64(len(body)) {
				t.Fatalf("Content-Length: %d", res.ContentLength)
			}
			got, err := io.ReadAll(src)
			if err != nil || string(got) != body {
				t.Fatalf("read %d bytes: %v", len(got), err)
			}
		})
	}
}

func TestHijack(t *testing.T) {
	server := httptest.NewServer(
		compress.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, "buffered")
			conn, rw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			rw.WriteString(
				"HTTP/1.1 202 Accepted\r\nContent-Length: 3\r\nConnection: close\r\n\r\nraw",
			)
			rw.Flush()
		})),
	)
	defer server.Close()
	req, _ := http.NewRequest("GET", server.URL, nil)
	req.Header.Set("Accept-Encoding", "br")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 202 || string(b) != "raw" {
		t.Fatalf("%s %q: %v", res.Status, b, err)
	}
}

func serve(w http.ResponseWriter, h http.HandlerFunc) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "br")
	compress.Handler(h).ServeHTTP(w, req)
}

func TestPanicDiscardsPrefix(t *testing.T) {
	rec := httptest.NewRecorder()
	defer func() {
		if recover() != "stop" || rec.Body.Len() != 0 {
			t.Fatal("panic swallowed or prefix committed")
		}
	}()
	serve(
		rec,
		func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "prefix"); panic("stop") },
	)
}

type shortWriter struct{ http.ResponseWriter }

func (shortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestDelayedWriteFailureAborts(t *testing.T) {
	defer func() {
		if got := recover(); got != http.ErrAbortHandler {
			t.Fatalf("panic: %v", got)
		}
	}()
	serve(shortWriter{httptest.NewRecorder()}, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "prefix")
	})
}

func TestFlushError(t *testing.T) {
	serve(shortWriter{httptest.NewRecorder()}, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "prefix")
		if err := http.NewResponseController(w).Flush(); !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("flush: %v", err)
		}
		if n, err := io.WriteString(w, "more"); n != 0 || !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("write: %d %v", n, err)
		}
	})
}

func TestDeferredHeaders(t *testing.T) {
	for _, explicit := range []bool{true, false} {
		h := compress.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Value", "before")
			w.Header().Set("Trailer", "X-End")
			if explicit {
				w.WriteHeader(201)
			}
			io.WriteString(w, "hello")
			w.Header().Set("X-Value", "after")
			w.Header().Set("X-End", "done")
		}))
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "br")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		res := rec.Result()
		if res.Header.Get("X-Value") != "before" || res.Trailer.Get("X-End") != "done" {
			t.Fatalf("headers: %v trailers: %v", res.Header, res.Trailer)
		}
	}
}

func TestSmallIdentityExcluded(t *testing.T) {
	h := compress.Handler(
		http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello") },
		),
	)
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "br,identity;q=0")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "br" {
		t.Fatal(rec.Header())
	}
}

func TestRejectedWriteStopsCopy(t *testing.T) {
	h := compress.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n, err := io.Copy(w, strings.NewReader("rejected body"))
		if n != 0 || !errors.Is(err, http.ErrBodyNotAllowed) {
			t.Errorf("copy: %d, %v", n, err)
		}
	}))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "*;q=0")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 406 || rec.Body.Len() != 0 {
		t.Fatal(rec.Code, rec.Body.String())
	}
}

func TestIdentityForbidden(t *testing.T) {
	for _, tc := range []struct {
		accept, cache string
		status, want  int
	}{
		{"*;q=0", "", 200, 406},
		{"gzip;q=0, identity;q=0", "", 200, 406},
		{"br, identity;q=0", "no-transform", 200, 406},
		{"br, identity;q=0", "", 206, 406},
		{"*;q=0", "", 204, 204},
		{"*;q=0", "", 304, 304},
		{"identity, *;q=0", "", 200, 200},
	} {
		h := compress.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", tc.cache)
			w.Header().Set("Content-Length", "5")
			w.WriteHeader(tc.status)
			if tc.status == 200 || tc.status == 206 {
				io.WriteString(w, "hello")
			}
		}))
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", tc.accept)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.want ||
			tc.want == 406 && (rec.Body.Len() != 0 || rec.Header().Get("Content-Length") != "") {
			t.Errorf("%+v: %d %v %q", tc, rec.Code, rec.Header(), rec.Body.String())
		}
	}
}
