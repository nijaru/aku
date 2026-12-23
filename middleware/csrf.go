package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net/http"

	"github.com/nijaru/aku/internal/render"
	"github.com/nijaru/aku/problem"
)

// CSRFOptions configures the CSRF middleware.
type CSRFOptions struct {
	// CookieName is the name of the cookie carrying the CSRF token.
	// Default: "csrf_token".
	CookieName string

	// HeaderName is the request header that may carry the CSRF token.
	// Default: "X-CSRF-Token".
	HeaderName string

	// FieldName is the form field that may carry the CSRF token.
	// Default: "_csrf".
	FieldName string

	// Secure sets the Secure flag on the token cookie. Enable it when
	// the application is served over HTTPS.
	Secure bool

	// SameSite sets the SameSite attribute on the token cookie.
	// Default: http.SameSiteLaxMode.
	SameSite http.SameSite
}

func (o *CSRFOptions) applyDefaults() {
	if o.CookieName == "" {
		o.CookieName = "csrf_token"
	}
	if o.HeaderName == "" {
		o.HeaderName = "X-CSRF-Token"
	}
	if o.FieldName == "" {
		o.FieldName = "_csrf"
	}
	if o.SameSite == 0 {
		o.SameSite = http.SameSiteLaxMode
	}
}

// CSRF returns a middleware that protects state-changing requests with a
// double-submit cookie token. Safe methods (GET, HEAD, OPTIONS, TRACE) are
// passed through and receive a fresh token cookie if none is present.
// Unsafe methods must present the token in the configured header or form
// field; it is compared against the cookie in constant time. The token
// cookie is not HttpOnly so client-side code can read it for the header.
//
// CSRF is opt-in: it only guards cookie-authenticated (browser) requests.
// Bearer-token and API-key clients are unaffected by the check itself, but
// CSRF still requires a valid token on unsafe requests, so do not apply it
// to purely token-authenticated APIs.
func CSRF(opts ...CSRFOptions) func(http.Handler) http.Handler {
	cfg := CSRFOptions{}
	if len(opts) > 0 {
		cfg = opts[0]
	}
	cfg.applyDefaults()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafeMethod(r.Method) {
				if cookieToken(r, cfg.CookieName) == "" {
					setTokenCookie(w, cfg, newCSRFToken())
				}
				next.ServeHTTP(w, r)
				return
			}

			expected := cookieToken(r, cfg.CookieName)
			submitted := r.Header.Get(cfg.HeaderName)
			if submitted == "" {
				// ParseMultipartForm is idempotent: request binding reuses
				// the parsed form instead of reading the body again.
				_ = r.ParseMultipartForm(32 << 20)
				if vals := r.PostForm[cfg.FieldName]; len(vals) > 0 {
					submitted = vals[0]
				}
			}

			if expected == "" || submitted == "" ||
				subtle.ConstantTimeCompare([]byte(expected), []byte(submitted)) != 1 {
				prob := problem.Forbidden("Invalid or missing CSRF token")
				render.Problem(w, prob.Status, prob)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	}
	return false
}

func cookieToken(r *http.Request, name string) string {
	cookie, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func setTokenCookie(w http.ResponseWriter, cfg CSRFOptions, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cfg.CookieName,
		Value:    token,
		Path:     "/",
		Secure:   cfg.Secure,
		SameSite: cfg.SameSite,
	})
}

func newCSRFToken() string {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic("aku: failed to read random bytes for CSRF token: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(buf[:])
}
