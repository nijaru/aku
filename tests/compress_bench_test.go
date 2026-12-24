package aku_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nijaru/aku/middleware"
)

// BenchmarkCompressBrotli exercises the Brotli path of Compress with a
// compressible JSON-ish body above the minimum-size threshold.
func BenchmarkCompressBrotli(b *testing.B) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":"` + strings.Repeat("a", 2000) + `"}`))
	})
	h := middleware.Compress(next)

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "br")

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}
