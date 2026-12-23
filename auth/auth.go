// Package auth provides credential extraction helpers and middleware for Aku.
//
// Use with the Auth section of Aku handler inputs:
//
//	type Input struct {
//	    Auth struct {
//	        Token auth.Bearer `msg:"Missing or invalid token"`
//	    }
//	    Path struct {
//	        ID string `path:"id"`
//	    }
//	}
//
//	func GetUser(ctx context.Context, in Input) (User, error) {
//	    token := in.Auth.Token // string, the bearer token
//	    ...
//	}
package auth

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Bearer is a simple string alias representing a bearer token.
// Place it in the Auth section of a handler input struct.
type Bearer string

// APIKey represents an API key credential.
// Place it in the Auth section with an `auth:"apikey:header:X-API-Key"` tag.
type APIKey string

// RequireBearer middleware returns 401 if the Authorization header does not
// contain a syntactically valid Bearer credential. It does not verify the token
// or authorize a subject; applications must add that policy separately. Use it
// when a route only needs the credential-shaped header and not its value.
func RequireBearer() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !hasBearerCredentials(r.Header.Get("Authorization")) {
				write401(w, "Missing or invalid bearer token", true)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAPIKey middleware returns 401 if the specified header is missing
// or empty. It does not verify the key or authorize a subject. Use it when the
// Unlike RequireBearer it sets no WWW-Authenticate header, since the
// credential is not a Bearer token.
func RequireAPIKey(headerName string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(headerName) == "" {
				write401(w, "Missing API key", false)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func hasBearerCredentials(value string) bool {
	parts := strings.Fields(value)
	return len(parts) == 2 && strings.EqualFold(parts[0], "Bearer")
}

func write401(w http.ResponseWriter, detail string, bearerChallenge bool) {
	w.Header().Set("Content-Type", "application/problem+json")
	if bearerChallenge {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(struct {
		Type   string `json:"type"`
		Title  string `json:"title"`
		Status int    `json:"status"`
		Detail string `json:"detail"`
	}{
		Type:   "about:blank",
		Title:  "Unauthorized",
		Status: http.StatusUnauthorized,
		Detail: detail,
	})
}
