package middleware

import (
	"bufio"
	"net"
	"net/http"
)

type statusCapture struct {
	http.ResponseWriter
	code, size  int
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
	n, err := w.ResponseWriter.Write(b)
	w.size += n
	return n, err
}

func (w *statusCapture) Flush() { _ = w.FlushError() }

func (w *statusCapture) FlushError() error {
	if !w.wroteHeader {
		w.wroteHeader = true
		w.code = http.StatusOK
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *statusCapture) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.wroteHeader = true
		w.code = http.StatusSwitchingProtocols
	}
	return conn, rw, err
}

func (w *statusCapture) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
