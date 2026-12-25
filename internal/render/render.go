package render

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// ErrStreamingUnsupported is returned when the ResponseWriter cannot flush.
var ErrStreamingUnsupported = errors.New("streaming unsupported")

// CommittedError reports a failure after the final status was sent.
type CommittedError struct{ Err error }

func (e *CommittedError) Error() string { return e.Err.Error() }
func (e *CommittedError) Unwrap() error { return e.Err }
func Committed(err error) error {
	if err == nil {
		return nil
	}
	return &CommittedError{err}
}

// Encoder marshals the complete value before calling Write. Delay both
// headers and status until then, and distinguish transport errors from codec errors.
type jsonSink struct {
	w       http.ResponseWriter
	status  int
	problem bool
}

func (s *jsonSink) Write(p []byte) (int, error) {
	h := s.w.Header()
	if s.problem {
		h.Set("Content-Type", "application/problem+json")
	} else if h.Get("Content-Type") == "" {
		h.Set("Content-Type", "application/json")
	}
	s.w.WriteHeader(s.status)
	n, err := s.w.Write(p)
	if n != len(p) && err == nil {
		err = io.ErrShortWrite
	}
	return n, Committed(err)
}

var sinks = sync.Pool{New: func() any { return new(jsonSink) }}

func encode(w http.ResponseWriter, status int, v any, problem bool) error {
	s := sinks.Get().(*jsonSink)
	*s = jsonSink{w, status, problem}
	defer func() { s.w = nil; sinks.Put(s) }()
	return json.NewEncoder(s).Encode(v)
}

func JSON(w http.ResponseWriter, status int, v any) error    { return encode(w, status, v, false) }
func Problem(w http.ResponseWriter, status int, v any) error { return encode(w, status, v, true) }

// Reader writes the reader content to the response with the given status and content type.
// Copy and close errors are returned to the caller.
func Reader(w http.ResponseWriter, status int, r io.Reader, contentType string) error {
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.WriteHeader(status)
	_, copyErr := io.Copy(w, r)
	var closeErr error
	if rc, ok := r.(io.ReadCloser); ok {
		closeErr = rc.Close()
	}
	return Committed(errors.Join(copyErr, closeErr))
}

// SSEEvent represents a single Server-Sent Event for the renderer.
type SSEEvent struct {
	ID    string
	Event string
	Data  any
}

// SSE executes the producer synchronously, propagating flush and write errors.
func SSE(
	w http.ResponseWriter,
	r *http.Request,
	send func(context.Context, func(SSEEvent) error) error,
) error {
	if _, ok := w.(http.Flusher); !ok {
		if _, ok := w.(interface{ FlushError() error }); !ok {
			return ErrStreamingUnsupported
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	controller := http.NewResponseController(w)
	if err := controller.Flush(); err != nil {
		return Committed(err)
	}
	return Committed(send(r.Context(), func(event SSEEvent) error {
		if err := r.Context().Err(); err != nil {
			return err
		}
		if err := writeSSEField(w, "id", event.ID); err != nil {
			return err
		}
		if err := writeSSEField(w, "event", event.Event); err != nil {
			return err
		}
		if event.Data != nil {
			var data string
			switch d := event.Data.(type) {
			case string:
				data = d
			case []byte:
				data = string(d)
			default:
				b, err := json.Marshal(d)
				if err != nil {
					return err
				}
				data = string(b)
			}
			if err := writeSSEData(w, data); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprint(w, "\n"); err != nil {
			return err
		}
		return controller.Flush()
	}))
}

func writeSSEField(w io.Writer, field, value string) error {
	if value == "" {
		return nil
	}
	value = strings.NewReplacer("\r", "", "\n", "").Replace(value)
	_, err := fmt.Fprintf(w, "%s: %s\n", field, value)
	return err
}

func writeSSEData(w io.Writer, data string) error {
	data = strings.ReplaceAll(data, "\r\n", "\n")
	data = strings.ReplaceAll(data, "\r", "\n")
	for line := range strings.SplitSeq(data, "\n") {
		if _, err := fmt.Fprintf(w, "data: %s\n", line); err != nil {
			return err
		}
	}
	return nil
}
