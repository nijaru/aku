package aku_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nijaru/aku"
)

type websocketBodyRequest struct {
	Body struct {
		Name string `json:"name"`
	}
}

func websocketBodyHandler(
	context.Context,
	websocketBodyRequest,
	*aku.Websocket[struct{}],
) error {
	return nil
}

func TestWebsocketHandshakeBodyErrorsUseHTTPStatusSemantics(t *testing.T) {
	tests := []struct {
		name       string
		config     aku.Config
		content    string
		body       string
		expectCode int
	}{
		{
			name: "unsupported media type",

			content:    "text/plain",
			body:       `{"name":"aku"}`,
			expectCode: http.StatusUnsupportedMediaType,
		},
		{
			name: "malformed JSON",

			content:    "application/json",
			body:       `{"name":`,
			expectCode: http.StatusUnprocessableEntity,
		},
		{
			name:       "oversized body",
			config:     aku.Config{MaxBodyBytes: 4},
			content:    "application/json",
			body:       `{"name":"aku"}`,
			expectCode: http.StatusRequestEntityTooLarge,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := mustBuild(t, test.config, aku.WS("/socket", websocketBodyHandler))
			req := httptest.NewRequest(
				http.MethodGet,
				"/socket",
				strings.NewReader(test.body),
			)
			req.Header.Set("Content-Type", test.content)
			recorder := httptest.NewRecorder()
			app.ServeHTTP(recorder, req)
			if recorder.Code != test.expectCode {
				t.Fatalf(
					"expected %d, got %d: %s",
					test.expectCode,
					recorder.Code,
					recorder.Body.String(),
				)
			}
		})
	}
}
