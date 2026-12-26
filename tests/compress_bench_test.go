package aku_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nijaru/aku/compress"
)

// BenchmarkCompressBrotli exercises the Brotli path of compress.Handler with a
// compressible JSON-ish body above the minimum-size threshold.
func BenchmarkCompressBrotli(b *testing.B) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":"` + strings.Repeat("a", 2000) + `"}`))
	})
	h := compress.Handler(next)

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "br")

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}

func BenchmarkSmallResponse(b *testing.B) {
	body := []byte(`{"status":"ok"}`)
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
	for _, accept := range []string{"bare", "identity", "br"} {
		b.Run(accept, func(b *testing.B) {
			var h http.Handler = next
			if accept != "bare" {
				h = compress.Handler(next)
			}
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("Accept-Encoding", accept)
			b.ReportAllocs()
			for b.Loop() {
				h.ServeHTTP(httptest.NewRecorder(), req)
			}
		})
	}
}
