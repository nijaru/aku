package aku_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nijaru/aku"
	"github.com/nijaru/aku/middleware"
	"github.com/nijaru/aku/test"
)

func TestMiddleware_SecurityHeaders_Defaults(t *testing.T) {
	wrap := middleware.SecurityHeaders()

	api := mustBuild(t, aku.Config{},
		aku.Get("/secure", func(ctx context.Context, in struct{}) (string, error) {
			return "ok", nil
		}),
	)
	app := wrap(api)

	test.Test(t, app).
		Get("/secure").
		ExpectStatus(http.StatusOK).
		ExpectHeader("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'").
		ExpectHeader("Strict-Transport-Security", "max-age=63072000").
		ExpectHeader("X-Frame-Options", "DENY").
		ExpectHeader("X-Content-Type-Options", "nosniff").
		ExpectHeader("Referrer-Policy", "strict-origin-when-cross-origin").
		ExpectHeader("Permissions-Policy", "accelerometer=(), camera=(), geolocation=(), gyroscope=(), magnetometer=(), microphone=(), payment=(), usb=(), interest-cohort=()").
		ExpectHeader("Cross-Origin-Opener-Policy", "same-origin").
		ExpectHeader("Cross-Origin-Resource-Policy", "same-origin").
		ExpectHeader("X-XSS-Protection", "0")
}

func TestMiddleware_SecurityHeaders_Custom(t *testing.T) {
	wrap := middleware.SecurityHeaders(middleware.SecurityHeadersOptions{
		ContentSecurityPolicy:     "default-src 'none'",
		HSTSMaxAge:                63072000,
		HSTSIncludeSubDomains:     true,
		HSTSPreload:               true,
		XFrameOptions:             "SAMEORIGIN",
		ReferrerPolicy:            "no-referrer",
		CrossOriginEmbedderPolicy: "require-corp",
	})

	api := mustBuild(t, aku.Config{},
		aku.Get("/secure", func(ctx context.Context, in struct{}) (string, error) {
			return "ok", nil
		}),
	)
	app := wrap(api)

	test.Test(t, app).
		Get("/secure").
		ExpectStatus(http.StatusOK).
		ExpectHeader("Content-Security-Policy", "default-src 'none'").
		ExpectHeader("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload").
		ExpectHeader("X-Frame-Options", "SAMEORIGIN").
		ExpectHeader("X-Content-Type-Options", "nosniff").
		ExpectHeader("Referrer-Policy", "no-referrer").
		ExpectHeader("Cross-Origin-Embedder-Policy", "require-corp")
}

func TestMiddleware_SecurityHeaders_DisabledHSTS(t *testing.T) {
	wrap := middleware.SecurityHeaders(middleware.SecurityHeadersOptions{
		HSTSMaxAge: -1,
	})

	api := mustBuild(t, aku.Config{},
		aku.Get("/secure", func(ctx context.Context, in struct{}) (string, error) {
			return "ok", nil
		}),
	)
	app := wrap(api)

	resp := test.Test(t, app).
		Get("/secure").
		Do()

	if resp.Header().Get("Strict-Transport-Security") != "" {
		t.Error("expected no HSTS header when disabled")
	}
}

func TestMiddleware_SecurityHeaders_DisabledHeaders(t *testing.T) {
	wrap := middleware.SecurityHeaders(middleware.SecurityHeadersOptions{
		DisabledHeaders: []string{
			"Content-Security-Policy",
			"X-Frame-Options",
			"X-Content-Type-Options",
		},
	})

	api := mustBuild(t, aku.Config{},
		aku.Get("/secure", func(ctx context.Context, in struct{}) (string, error) {
			return "ok", nil
		}),
	)
	app := wrap(api)

	resp := test.Test(t, app).
		Get("/secure").
		Do()

	for _, header := range []string{
		"Content-Security-Policy",
		"X-Frame-Options",
		"X-Content-Type-Options",
	} {
		if resp.Header().Get(header) != "" {
			t.Fatalf("expected %s to be disabled, got %q", header, resp.Header().Get(header))
		}
	}
	if resp.Header().Get("Referrer-Policy") == "" {
		t.Fatal("expected other default security headers to remain enabled")
	}
}

func TestMiddleware_SecurityHeaders_NoCOEPByDefault(t *testing.T) {
	wrap := middleware.SecurityHeaders()

	api := mustBuild(t, aku.Config{},
		aku.Get("/secure", func(ctx context.Context, in struct{}) (string, error) {
			return "ok", nil
		}),
	)
	app := wrap(api)

	resp := test.Test(t, app).
		Get("/secure").
		Do()

	if resp.Header().Get("Cross-Origin-Embedder-Policy") != "" {
		t.Error("expected no COEP header by default (too aggressive for general use)")
	}
}

func TestMiddleware_SecurityHeaders_EmptyOptions(t *testing.T) {
	wrap := middleware.SecurityHeaders(middleware.SecurityHeadersOptions{})

	api := mustBuild(t, aku.Config{},
		aku.Get("/secure", func(ctx context.Context, in struct{}) (string, error) {
			return "ok", nil
		}),
	)
	app := wrap(api)

	test.Test(t, app).
		Get("/secure").
		ExpectStatus(http.StatusOK).
		ExpectHeader("X-Content-Type-Options", "nosniff")
}

func TestMiddleware_Recover(t *testing.T) {
	wrap := middleware.Recover

	api := mustBuild(t, aku.Config{},
		aku.Get("/panic", func(ctx context.Context, in struct{}) (string, error) {
			panic("boom")
		}),
	)
	app := wrap(api)

	test.Test(t, app).
		Get("/panic").
		ExpectStatus(http.StatusInternalServerError).
		ExpectJSON(map[string]any{
			"type":   "https://aku.sh/problems/internal-error",
			"title":  "Internal Server Error",
			"status": float64(500),
			"detail": "panic recovered",
		})
}

func TestMiddleware_Timeout(t *testing.T) {
	wrap := middleware.Timeout(10 * time.Millisecond)

	api := mustBuild(t, aku.Config{},
		aku.Get("/slow", func(ctx context.Context, in struct{}) (string, error) {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(50 * time.Millisecond):
				return "done", nil
			}
		}),
	)
	app := wrap(api)

	test.Test(t, app).
		Get("/slow").
		ExpectStatus(http.StatusInternalServerError)
}

func TestMiddleware_CORS(t *testing.T) {
	wrap := middleware.CORS(middleware.CORSOptions{
		AllowedOrigins: []string{"http://example.com"},
		AllowedMethods: []string{"GET", "POST"},
		AllowedHeaders: []string{"Content-Type"},
	})

	api := mustBuild(t, aku.Config{},
		aku.Get("/cors", func(ctx context.Context, in struct{}) (string, error) {
			return "ok", nil
		}),
	)
	app := wrap(api)

	t.Run("Valid Origin", func(t *testing.T) {
		test.Test(t, app).
			Get("/cors").
			WithHeader("Origin", "http://example.com").
			ExpectStatus(http.StatusOK).
			ExpectHeader("Access-Control-Allow-Origin", "http://example.com").
			ExpectHeader("Vary", "Origin")
	})

	t.Run("Invalid Origin", func(t *testing.T) {
		resp := test.Test(t, app).
			Get("/cors").
			WithHeader("Origin", "http://attacker.com").
			Do()

		if resp.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Error("expected no CORS header for invalid origin")
		}
	})

	t.Run("Plain Options passes through", func(t *testing.T) {
		// A plain OPTIONS request is not a preflight; it must reach the
		// handler instead of short-circuiting with 204.
		test.Test(t, app).
			Options("/cors").
			WithHeader("Origin", "http://example.com").
			ExpectStatus(http.StatusMethodNotAllowed)
	})

	t.Run("Preflight", func(t *testing.T) {
		test.Test(t, app).
			Options("/cors").
			WithHeader("Origin", "http://example.com").
			WithHeader("Access-Control-Request-Method", "POST").
			ExpectStatus(http.StatusNoContent).
			ExpectHeader("Access-Control-Allow-Methods", "GET, POST").
			ExpectHeader("Vary", "Origin, Access-Control-Request-Method, Access-Control-Request-Headers")
	})
}

type failedFlush struct {
	*httptest.ResponseRecorder
	err error
}

func (w failedFlush) FlushError() error { return w.err }

func TestMiddlewareForwardsFlushErrors(t *testing.T) {
	want := errors.New("flush failed")
	var got error
	h := middleware.Recover(
		middleware.Logger(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			got = http.NewResponseController(w).Flush()
		})),
	)
	h.ServeHTTP(failedFlush{httptest.NewRecorder(), want}, httptest.NewRequest("GET", "/", nil))
	if !errors.Is(got, want) {
		t.Fatalf("flush: %v", got)
	}
}
