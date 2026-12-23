package middleware

import (
	"bufio"
	"net"
	"net/http"
)

type statusCapture struct {
	http.ResponseWriter
	code        int
	wroteHeader bool
}

func (w *statusCapture) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	w.wroteHeader = true
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusCapture) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.wroteHeader = true
		w.code = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusCapture) Flush() {
	if !w.wroteHeader {
		w.wroteHeader = true
		w.code = http.StatusOK
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusCapture) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	conn, rw, err := h.Hijack()
	if err == nil {
		w.wroteHeader = true
		w.code = http.StatusSwitchingProtocols
	}
	return conn, rw, err
}

func (w *statusCapture) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
