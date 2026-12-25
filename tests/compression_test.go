package aku_test

import (
	"bytes"
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/klauspost/compress/gzip"
	"github.com/klauspost/compress/zstd"
	"github.com/nijaru/aku"
	"github.com/nijaru/aku/compress"
	"github.com/nijaru/brotli"
)

func TestCompressionMiddleware(t *testing.T) {
	type In struct{}
	type Out struct {
		Message string `json:"message"`
	}

	h := func(ctx context.Context, in In) (Out, error) {
		return Out{Message: strings.Repeat("a", 2000)}, nil
	}

	app := compress.Handler(mustBuild(t, aku.Config{}, aku.Get("/test", h)))

	t.Run("Brotli", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("Accept-Encoding", "br")
		rec := httptest.NewRecorder()

		app.ServeHTTP(rec, req)

		if rec.Header().Get("Content-Encoding") != "br" {
			t.Errorf("expected Content-Encoding br, got %s", rec.Header().Get("Content-Encoding"))
		}

		br := brotli.GetReader(rec.Body)
		data, err := io.ReadAll(br)
		brotli.PutReader(br)
		if err != nil {
			t.Fatal(err)
		}

		expected := `{"message":"` + strings.Repeat("a", 2000) + `"}
`
		if string(data) != expected {
			t.Errorf("expected len %d, got len %d", len(expected), len(data))
		}
	})

	t.Run("Zstd", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("Accept-Encoding", "zstd")
		rec := httptest.NewRecorder()

		app.ServeHTTP(rec, req)

		if rec.Header().Get("Content-Encoding") != "zstd" {
			t.Errorf("expected Content-Encoding zstd, got %s", rec.Header().Get("Content-Encoding"))
		}

		zr, err := zstd.NewReader(rec.Body)
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()

		data, err := io.ReadAll(zr)
		if err != nil {
			t.Fatal(err)
		}

		expected := `{"message":"` + strings.Repeat("a", 2000) + `"}
`
		if string(data) != expected {
			t.Errorf("expected len %d, got len %d", len(expected), len(data))
		}
	})

	t.Run("Gzip", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()

		app.ServeHTTP(rec, req)

		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("expected Content-Encoding gzip, got %s", rec.Header().Get("Content-Encoding"))
		}

		gr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatal(err)
		}
		defer gr.Close()

		data, err := io.ReadAll(gr)
		if err != nil {
			t.Fatal(err)
		}

		expected := `{"message":"` + strings.Repeat("a", 2000) + `"}
`
		if string(data) != expected {
			t.Errorf("expected len %d, got len %d", len(expected), len(data))
		}
	})

	t.Run("NoCompression", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		rec := httptest.NewRecorder()

		app.ServeHTTP(rec, req)

		if rec.Header().Get("Content-Encoding") != "" {
			t.Errorf("expected no Content-Encoding, got %s", rec.Header().Get("Content-Encoding"))
		}

		expected := `{"message":"` + strings.Repeat("a", 2000) + `"}
`
		if rec.Body.String() != expected {
			t.Errorf("expected len %d, got len %d", len(expected), rec.Body.Len())
		}
	})

	t.Run("BrotliDisabledByQuality", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("Accept-Encoding", "br;q=0, gzip")
		rec := httptest.NewRecorder()

		app.ServeHTTP(rec, req)

		if rec.Header().Get("Content-Encoding") == "br" {
			t.Fatal("brotli must not be used when Accept-Encoding sets br;q=0")
		}
	})

	t.Run("BrotliTokenMustMatch", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("Accept-Encoding", "xbr")
		rec := httptest.NewRecorder()

		app.ServeHTTP(rec, req)

		if rec.Header().Get("Content-Encoding") == "br" {
			t.Fatal("brotli must not be used for a partial encoding token match")
		}
	})

	t.Run("BrotliWildcard", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("Accept-Encoding", "gzip;q=0.25, *;q=0.5")
		rec := httptest.NewRecorder()

		app.ServeHTTP(rec, req)

		if rec.Header().Get("Content-Encoding") != "br" {
			t.Errorf(
				"expected wildcard to allow Brotli, got %s",
				rec.Header().Get("Content-Encoding"),
			)
		}
	})

	t.Run("ClientPrefersGzip", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("Accept-Encoding", "gzip, *;q=0.5")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("ExplicitZeroOverridesWildcard", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("Accept-Encoding", "br;q=0, *;q=1")
		rec := httptest.NewRecorder()

		app.ServeHTTP(rec, req)

		if rec.Header().Get("Content-Encoding") == "br" {
			t.Fatal("explicit br;q=0 must override wildcard acceptance")
		}
	})

	t.Run("SmallResponseNotCompressed", func(t *testing.T) {
		// Below the minimum size, Brotli overhead exceeds the savings.
		app := compress.Handler(
			mustBuild(
				t,
				aku.Config{},
				aku.Get("/small", func(ctx context.Context, in In) (Out, error) {
					return Out{Message: "ok"}, nil
				}),
			),
		)

		req := httptest.NewRequest("GET", "/small", nil)
		req.Header.Set("Accept-Encoding", "br")
		rec := httptest.NewRecorder()

		app.ServeHTTP(rec, req)

		if rec.Header().Get("Content-Encoding") != "" {
			t.Errorf(
				"expected no Content-Encoding for small response, got %s",
				rec.Header().Get("Content-Encoding"),
			)
		}
		if rec.Body.String() != "{\"message\":\"ok\"}\n" {
			t.Errorf("expected plaintext small response, got %q", rec.Body.String())
		}
	})

	t.Run("NonCompressibleType", func(t *testing.T) {
		// Register a route that returns an image (mocked)
		app := compress.Handler(
			mustBuild(
				t,
				aku.Config{},
				aku.Get("/image", func(ctx context.Context, in In) (aku.Stream, error) {
					return aku.Stream{
						Reader:      bytes.NewReader([]byte("fake-image-data")),
						ContentType: "image/png",
					}, nil
				}),
			),
		)

		req := httptest.NewRequest("GET", "/image", nil)
		req.Header.Set("Accept-Encoding", "br")
		rec := httptest.NewRecorder()

		app.ServeHTTP(rec, req)

		if rec.Header().Get("Content-Encoding") != "" {
			t.Errorf(
				"expected no Content-Encoding for image/png, got %s",
				rec.Header().Get("Content-Encoding"),
			)
		}
		if rec.Body.String() != "fake-image-data" {
			t.Errorf("expected fake-image-data, got %s", rec.Body.String())
		}
	})
}
