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
		app        *aku.App
		content    string
		body       string
		expectCode int
	}{
		{
			name:       "unsupported media type",
			app:        aku.New(),
			content:    "text/plain",
			body:       `{"name":"aku"}`,
			expectCode: http.StatusUnsupportedMediaType,
		},
		{
			name:       "malformed JSON",
			app:        aku.New(),
			content:    "application/json",
			body:       `{"name":`,
			expectCode: http.StatusUnprocessableEntity,
		},
		{
			name:       "oversized body",
			app:        aku.New(aku.WithMaxBodyBytes(4)),
			content:    "application/json",
			body:       `{"name":"aku"}`,
			expectCode: http.StatusRequestEntityTooLarge,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := aku.WS(test.app, "/socket", websocketBodyHandler); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(
				http.MethodGet,
				"/socket",
				strings.NewReader(test.body),
			)
			req.Header.Set("Content-Type", test.content)
			recorder := httptest.NewRecorder()
			test.app.ServeHTTP(recorder, req)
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
