// Package compress negotiates HTTP response compression.
package compress

import (
	"bufio"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"strings"

	"github.com/klauspost/compress/gzhttp"
	"github.com/klauspost/compress/gzhttp/writer/gzkp"
	"github.com/klauspost/compress/gzhttp/writer/zstdkp"
	"github.com/klauspost/compress/gzip"
	"github.com/klauspost/compress/zstd"
	"github.com/nijaru/brotli"
)

const minSize = 1024

var brotliPool = brotli.NewWriterPool(2)

// Handler breaks quality ties in favor of Brotli, then Zstandard, then gzip. Flushing before the
// first 1024 bytes normally bypasses compression. An explicit refusal of identity
// skips the size threshold for eligible bodies.
func Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rw := &responseWriter{ResponseWriter: w}
		if r.Method != http.MethodHead {
			accept := strings.Join(r.Header.Values("Accept-Encoding"), ",")
			rw.coding, rw.force = selectCoding(accept)
		}
		// Releasing a Brotli workspace never writes. Only finish streams on a
		// normal return: a panic or hijack must not send buffered data or a trailer.
		defer func() {
			if br, ok := rw.encoder.(*brotli.Writer); ok {
				brotliPool.Put(br)
			}
		}()
		next.ServeHTTP(rw, r)
		if rw.err != nil {
			return
		}
		// There is no caller left to report a delayed write or close failure to.
		if rw.commit(false) != nil || (rw.encoder != nil && rw.encoder.Close() != nil) {
			panic(http.ErrAbortHandler)
		}
	})
}

type encoder interface {
	io.WriteCloser
	Flush() error
}

type responseWriter struct {
	http.ResponseWriter
	coding    string
	force     bool
	rejected  bool
	snapshot  http.Header
	status    int
	prefix    []byte
	committed bool
	encoder   encoder
	err       error
}

func (w *responseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *responseWriter) WriteHeader(status int) {
	if w.status != 0 || w.err != nil {
		return
	}
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.status = status
	switch status {
	case http.StatusSwitchingProtocols, http.StatusNoContent, http.StatusResetContent,
		http.StatusPartialContent, http.StatusNotModified:
		w.commit(false)
	default:
		if !w.eligible() {
			w.commit(false)
		} else {
			// WriteHeader freezes the final headers even while the body is pending.
			w.snapshot = w.Header().Clone()
		}
	}
}

func (w *responseWriter) eligible() bool {
	h := w.pendingHeader()
	if w.coding == "" || h.Get("Content-Range") != "" || h.Get("Content-Encoding") != "" ||
		len(h[gzhttp.HeaderNoCompression]) > 0 {
		return false
	}
	for _, line := range h.Values("Cache-Control") {
		for directive := range strings.SplitSeq(line, ",") {
			if strings.EqualFold(strings.TrimSpace(directive), "no-transform") {
				return false
			}
		}
	}
	ct := h.Get("Content-Type")
	if w.coding == "br" {
		return isCompressible(ct)
	}
	return ct == "" || gzhttp.DefaultContentTypeFilter(ct)
}

func (w *responseWriter) pendingHeader() http.Header {
	if w.snapshot != nil {
		return w.snapshot
	}
	return w.Header()
}

func vary(h http.Header) {
	for _, line := range h.Values("Vary") {
		for token := range strings.SplitSeq(line, ",") {
			token = strings.TrimSpace(token)
			if token == "*" || strings.EqualFold(token, "Accept-Encoding") {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}

func (w *responseWriter) commit(compress bool) error {
	if w.committed {
		return w.err
	}
	w.committed = true
	h := w.Header()
	if w.snapshot != nil {
		late := h.Clone()
		clear(h)
		maps.Copy(h, w.snapshot)
		w.snapshot = nil
		// net/http reads trailer values from the live header after commitment.
		defer func() {
			for _, line := range h.Values("Trailer") {
				for name := range strings.SplitSeq(line, ",") {
					key := http.CanonicalHeaderKey(strings.TrimSpace(name))
					if values, ok := late[key]; ok {
						h[key] = values
					}
				}
			}
			for key, values := range late {
				if strings.HasPrefix(key, http.TrailerPrefix) {
					h[key] = values
				}
			}
		}()
	}
	// If identity was excluded, never fall back to sending an unencoded
	// representation. Pre-encoded responses belong to the underlying handler.
	if w.force && !compress && h.Get("Content-Encoding") == "" {
		switch w.status {
		case http.StatusSwitchingProtocols,
			http.StatusNoContent,
			http.StatusResetContent,
			http.StatusNotModified:
		default:
			if w.status != http.StatusPartialContent && w.eligible() {
				compress = true
			} else {
				w.status = http.StatusNotAcceptable
				w.rejected = true
				for _, name := range []string{"Content-Length", "Content-Type", "Content-Range", "ETag", "Last-Modified", "Accept-Ranges", "Trailer"} {
					h.Del(name)
				}
			}
		}
	}
	h.Del(gzhttp.HeaderNoCompression)
	vary(h)
	if compress {
		h.Del("Content-Length")
		h.Del("Accept-Ranges")
		if tag := h.Get("ETag"); strings.HasPrefix(tag, "\"") {
			h.Set("ETag", "W/"+tag)
		}
		h.Set("Content-Encoding", w.coding)
		switch w.coding {
		case "br":
			w.encoder = brotliPool.Get(w.ResponseWriter)
		case "zstd":
			w.encoder = zstdkp.NewWriter(w.ResponseWriter, int(zstd.SpeedFastest))
		case "gzip":
			w.encoder = gzkp.NewWriter(w.ResponseWriter, gzip.DefaultCompression)
		}
	}
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.ResponseWriter.WriteHeader(w.status)
	if len(w.prefix) > 0 {
		_, w.err = w.write(w.prefix)
		w.prefix = nil
	}
	return w.err
}

func (w *responseWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if w.status == 0 {
		w.status = http.StatusOK
		if !w.eligible() {
			w.commit(false)
		}
	}
	if !w.committed {
		h := w.pendingHeader()
		if len(p) > 0 && h.Get("Content-Type") == "" {
			h.Set("Content-Type", http.DetectContentType(p))
		}
		compress := w.eligible()
		// Never copy the threshold-crossing write. An error draining earlier
		// writes means no bytes from this call have been consumed.
		if compress && !w.force && len(p) < minSize-len(w.prefix) {
			if w.snapshot == nil {
				w.snapshot = h.Clone()
			}
			if w.prefix == nil && len(p) > 0 {
				w.prefix = make([]byte, 0, minSize)
			}
			w.prefix = append(w.prefix, p...)
			return len(p), nil
		}
		if err := w.commit(compress); err != nil {
			return 0, err
		}
	}
	return w.write(p)
}

func (w *responseWriter) write(p []byte) (int, error) {
	if w.rejected {
		return len(p), nil
	}
	var dst io.Writer = w.ResponseWriter
	if w.encoder != nil {
		dst = w.encoder
	}
	n, err := dst.Write(p)
	if n != len(p) && err == nil {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}

func (w *responseWriter) FlushError() error {
	if w.err != nil {
		return w.err
	}
	if err := w.commit(false); err != nil {
		return err
	}
	if w.encoder != nil {
		if w.err = w.encoder.Flush(); w.err != nil {
			return w.err
		}
	}
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if !errors.Is(err, http.ErrNotSupported) {
		w.err = err
	}
	return err
}

func (w *responseWriter) Flush() { _ = w.FlushError() }

func (w *responseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.err = http.ErrHijacked
	}
	return conn, rw, err
}
