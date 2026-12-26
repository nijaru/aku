// Package credential shares credential syntax between binding and middleware.
package credential

import (
	"net/http"
	"strings"
)

// Bearer accepts one RFC 6750 b64token, not a list of credentials.
func Bearer(h http.Header) (string, bool) {
	values := h.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}
	scheme, rest, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token := strings.TrimLeft(rest, " ")
	base := strings.TrimRight(token, "=")
	if base == "" {
		return "", false
	}
	for i := 0; i < len(base); i++ {
		c := base[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || strings.IndexByte("-._~+/", c) >= 0) {
			return "", false
		}
	}
	return token, true
}

// HeaderKey rejects repeated and comma-combined API key fields.
func HeaderKey(h http.Header, name string) (string, bool) {
	values := h.Values(name)
	if len(values) != 1 || strings.Contains(values[0], ",") {
		return "", false
	}
	key := strings.TrimSpace(values[0])
	return key, key != ""
}
