package render

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ErrStreamingUnsupported is returned when the ResponseWriter cannot flush.
var ErrStreamingUnsupported = errors.New("streaming unsupported")

// JSON renders a success payload as JSON with the specified status code.
// The payload is marshaled before the response is committed, so a marshal
// error is returned without writing a status or body.
func JSON[T any](w http.ResponseWriter, status int, v T) error {
	// Encoder finishes marshaling before its first Write. For 200 that
	// write can commit the implicit status without a second JSON buffer.
	if status == http.StatusOK {
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "application/json")
		}
		return json.NewEncoder(w).Encode(v)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	return writeAll(w, append(b, '\n'))
}

// Problem renders an RFC 9457 Problem Details for HTTP APIs. As with JSON,
// the payload is marshaled before the response is committed.
func Problem[T any](w http.ResponseWriter, status int, v T) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	return writeAll(w, append(b, '\n'))
}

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
	return errors.Join(copyErr, closeErr)
}

// SSEEvent represents a single Server-Sent Event for the renderer.
type SSEEvent struct {
	ID    string
	Event string
	Data  any
}

// SSE streams Server-Sent Events from a channel. Write and marshal errors
// are returned to the caller; a closed channel or a cancelled request
// context ends the stream without an error.
func SSE(w http.ResponseWriter, r *http.Request, events <-chan SSEEvent) error {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// Note: Transfer-Encoding chunked is automatically added by Go if we don't set Content-Length.

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return ErrStreamingUnsupported
	}

	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return nil
		case event, ok := <-events:
			if !ok {
				return nil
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
			flusher.Flush()
		}
	}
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

func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		b = b[n:]
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}
