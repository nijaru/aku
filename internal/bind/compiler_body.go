package bind

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"slices"
	"strings"
)

var ErrUnsupportedMediaType = errors.New("unsupported request media type")

// compileBody creates an internalExtractor for the Body section of the request struct.
func compileBody(
	sectionIdx int,
	typ reflect.Type,
	required bool,
	mediaTypes []string,
) internalExtractor {
	return func(ctx context.Context, r *http.Request, v reflect.Value, cfg *Config) error {
		if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
			if required {
				return &BindError{Source: "body", Err: errors.New("request body is required")}
			}
			return nil
		}
		limit := int64(0)
		if cfg != nil {
			limit = cfg.MaxBodyBytes
		}
		var (
			data []byte
			err  error
		)
		if limit > 0 {
			data, err = io.ReadAll(io.LimitReader(r.Body, limit+1))
			if err != nil {
				return &BindError{Source: "body", Err: err}
			}
			if int64(len(data)) > limit {
				return &BindError{Source: "body", Err: &http.MaxBytesError{Limit: limit}}
			}
		} else {
			data, err = io.ReadAll(r.Body)
			if err != nil {
				return &BindError{Source: "body", Err: err}
			}
		}
		if len(bytes.TrimSpace(data)) == 0 {
			if required {
				return &BindError{Source: "body", Err: errors.New("request body is required")}
			}
			return nil
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || !acceptsJSONMediaType(mediaType, mediaTypes) {
			return &BindError{
				Source: "body",
				Err:    fmt.Errorf("%w: %q", ErrUnsupportedMediaType, r.Header.Get("Content-Type")),
			}
		}

		section := v.Field(sectionIdx)
		// The bounded body is already in memory. Unmarshal checks the whole
		// input, including trailing data, without a second decoder buffer.
		if cfg == nil || !cfg.StrictJSON {
			if err := json.Unmarshal(data, section.Addr().Interface()); err != nil {
				return &BindError{Source: "body", Err: err}
			}
			return nil
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(section.Addr().Interface()); err != nil {
			return &BindError{Source: "body", Err: err}
		}
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			if err == nil {
				err = errors.New("body must contain a single JSON value")
			}
			return &BindError{Source: "body", Err: err}
		}
		return nil
	}
}

func acceptsJSONMediaType(mediaType string, mediaTypes []string) bool {
	return slices.Contains(mediaTypes, mediaType) ||
		(strings.HasSuffix(mediaType, "+json") && strings.Contains(mediaType, "/"))
}
