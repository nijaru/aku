package aku

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	root "github.com/nijaru/aku"
)

type valueWithPointerReader struct {
	Payload string
}

func (*valueWithPointerReader) Read([]byte) (int, error) {
	return 0, io.EOF
}

type createdResponse struct {
	Status   int         `status:""`
	Location string      `          header:"Location"`
	Session  http.Cookie `                            cookie:""`
	Body     root.HTML   `                                      body:""`
}

func TestStructuredResponseWritesMetadataAndBody(t *testing.T) {
	app := root.New()
	if err := root.Post(app, "/items", func(context.Context, struct{}) (createdResponse, error) {
		return createdResponse{
			Status:   http.StatusCreated,
			Location: "/items/1",
			Session:  http.Cookie{Name: "session", Value: "new"},
			Body:     "<h1>created</h1>",
		}, nil
	}); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/items", nil))

	if recorder.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", recorder.Code)
	}
	if got := recorder.Header().Get("Location"); got != "/items/1" {
		t.Fatalf("expected Location header, got %q", got)
	}
	if got := recorder.Header().Get("Set-Cookie"); !strings.Contains(got, "session=new") {
		t.Fatalf("expected session cookie, got %q", got)
	}
	if got := recorder.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("expected HTML content type, got %q", got)
	}
	if got := recorder.Body.String(); got != "<h1>created</h1>" {
		t.Fatalf("unexpected body %q", got)
	}
}

func TestBuiltInResponseKinds(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		register    func(*root.App) error
		status      int
		contentType string
		body        string
	}{
		{
			name: "text",
			path: "/text",
			register: func(app *root.App) error {
				return root.Get(app, "/text", func(context.Context, struct{}) (root.Text, error) {
					return "hello", nil
				})
			},
			status:      http.StatusOK,
			contentType: "text/plain; charset=utf-8",
			body:        "hello",
		},
		{
			name: "bytes",
			path: "/bytes",
			register: func(app *root.App) error {
				return root.Get(app, "/bytes", func(context.Context, struct{}) (root.Bytes, error) {
					return []byte("raw"), nil
				})
			},
			status:      http.StatusOK,
			contentType: "application/octet-stream",
			body:        "raw",
		},
		{
			name: "redirect",
			path: "/redirect",
			register: func(app *root.App) error {
				return root.Get(
					app,
					"/redirect",
					func(context.Context, struct{}) (root.Redirect, error) {
						return root.Redirect{
							Location: "/target",
							Status:   http.StatusTemporaryRedirect,
						}, nil
					},
				)
			},
			status: http.StatusTemporaryRedirect,
			body:   "<a href=\"/target\">Temporary Redirect</a>.\n\n",
		},
		{
			name: "no content",
			path: "/empty",
			register: func(app *root.App) error {
				return root.Get(
					app,
					"/empty",
					func(context.Context, struct{}) (root.NoContent, error) {
						return root.NoContent{}, nil
					},
				)
			},
			status: http.StatusNoContent,
			body:   "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := root.New()
			if err := test.register(app); err != nil {
				t.Fatal(err)
			}
			recorder := httptest.NewRecorder()
			app.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, test.path, nil))
			if recorder.Code != test.status {
				t.Fatalf("expected %d, got %d", test.status, recorder.Code)
			}
			if test.contentType != "" && recorder.Header().Get("Content-Type") != test.contentType {
				t.Fatalf(
					"expected content type %q, got %q",
					test.contentType,
					recorder.Header().Get("Content-Type"),
				)
			}
			if got := recorder.Body.String(); got != test.body {
				t.Fatalf("expected body %q, got %q", test.body, got)
			}
		})
	}
}

func TestFileResponseUsesServeContent(t *testing.T) {
	app := root.New()
	if err := root.Get(
		app,
		"/download",
		func(context.Context, struct{}) (root.FileResponse, error) {
			return root.FileResponse{
				Content:     strings.NewReader("file contents"),
				Name:        "report.txt",
				ContentType: "text/plain; charset=utf-8",
			}, nil
		},
	); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/download", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("unexpected content type %q", got)
	}
	if got := recorder.Body.String(); got != "file contents" {
		t.Fatalf("unexpected body %q", got)
	}
}

func TestNoContentCanSelectItsStatus(t *testing.T) {
	app := root.New()
	if err := root.Get(app, "/reset", func(context.Context, struct{}) (root.NoContent, error) {
		return root.NoContent{Status: http.StatusResetContent}, nil
	}); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/reset", nil))
	if recorder.Code != http.StatusResetContent {
		t.Fatalf("expected 205, got %d", recorder.Code)
	}
}

func TestValueWithPointerReaderMethodRemainsJSON(t *testing.T) {
	app := root.New()
	if err := root.Get(
		app,
		"/value-reader",
		func(context.Context, struct{}) (valueWithPointerReader, error) {
			return valueWithPointerReader{Payload: "json"}, nil
		},
	); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/value-reader", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["Payload"] != "json" {
		t.Fatalf("expected JSON response, got %q", recorder.Body.String())
	}
}
