package compress

import (
	"strconv"
	"strings"
)

func isCompressible(ct string) bool {
	if ct == "" {
		return true // Assume compressible if unknown (e.g. first write)
	}
	ct = strings.ToLower(ct)
	return strings.Contains(ct, "text/") ||
		strings.Contains(ct, "json") ||
		strings.Contains(ct, "javascript") ||
		strings.Contains(ct, "xml") ||
		strings.Contains(ct, "html")
}

// Prefer the client's weights, breaking ties in server preference order.
// An explicit coding always takes precedence over a wildcard, even at q=0.
func selectCoding(header string) (coding string, identityForbidden bool) {
	names := [...]string{"br", "zstd", "gzip", "identity", "*"}
	weights := [...]float64{-1, -1, -1, -1, -1}

	for part := range strings.SplitSeq(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		coding, params, _ := strings.Cut(part, ";")
		coding = strings.TrimSpace(coding)
		q := 1.0
		for param := range strings.SplitSeq(params, ";") {
			key, value, ok := strings.Cut(strings.TrimSpace(param), "=")
			if !ok || !strings.EqualFold(key, "q") {
				continue
			}
			parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil || !(parsed >= 0 && parsed <= 1) {
				q = 0
			} else {
				q = parsed
			}
			break
		}

		for i, name := range names {
			if strings.EqualFold(coding, name) {
				weights[i] = q
				break
			}
		}
	}
	best := ""
	score := max(0, weights[3])
	for i, name := range names[:3] {
		q := weights[i]
		if q < 0 {
			q = weights[4]
		}
		if q > score || (q == score && q > 0 && best == "") {
			score = q
			best = name
		}
	}
	return best, weights[3] == 0 || (weights[3] < 0 && weights[4] == 0)
}
