package middleware

import (
	"net/http"

	"github.com/nijaru/aku/internal/bytesize"
	"github.com/nijaru/aku/internal/render"
	"github.com/nijaru/aku/problem"
)

// BodySizeLimitConfig configures the request body size limit middleware.
type BodySizeLimitConfig struct {
	// MaxBodyBytes is the maximum allowed request body size in bytes.
	// Default: 1 MB.
	MaxBodyBytes int64
}

func (c *BodySizeLimitConfig) applyDefaults() {
	if c.MaxBodyBytes <= 0 {
		c.MaxBodyBytes = 1 << 20 // 1 MB
	}
}

// BodySizeLimit returns middleware that rejects requests whose body exceeds
// the configured byte limit with a 413 Payload Too Large response.
//
// Two enforcement mechanisms:
//  1. Fast path: if Content-Length is present and exceeds the limit,
//     the request is rejected immediately.
//  2. Enforcement path: the body is wrapped with http.MaxBytesReader for
//     chunked or unknown-size bodies, preventing reads past the limit.
func BodySizeLimit(cfg BodySizeLimitConfig) func(http.Handler) http.Handler {
	cfg.applyDefaults()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > cfg.MaxBodyBytes {
				writeTooLarge(w, cfg.MaxBodyBytes)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, cfg.MaxBodyBytes)
			next.ServeHTTP(w, r)
		})
	}
}

func writeTooLarge(w http.ResponseWriter, limit int64) {
	prob := problem.PayloadTooLarge(
		"Request body exceeds maximum allowed size of " + bytesize.HumanBytes(limit),
	)
	_ = render.Problem(w, prob.Status, prob)
}
