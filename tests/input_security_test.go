package aku_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nijaru/aku"
	"github.com/nijaru/aku/auth"
	"github.com/nijaru/aku/middleware"
)

func TestMalformedQueryIsNotPartiallyBound(t *testing.T) {
	type input struct {
		Name *string `query:"name"`
	}
	api := mustBuild(
		t,
		aku.Config{},
		aku.Get("/", func(context.Context, input) (string, error) { return "ok", nil }),
	)
	for _, query := range []string{"name=%zz", "name=valid&%xx=secret", "name=one;name=two", "name=secret%"} {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", "/?"+query, nil))
		if w.Code != 422 || strings.Contains(w.Body.String(), "secret") {
			t.Errorf("%s: %d %s", query, w.Code, w.Body.String())
		}
	}
}

func TestAmbiguousCredentials(t *testing.T) {
	type input struct {
		Token    *string `auth:"bearer"`
		Key      *string `auth:"apikey:header:X-Key"`
		QueryKey *string `auth:"apikey:query:key"`
	}
	api := mustBuild(
		t,
		aku.Config{},
		aku.Get("/", func(context.Context, input) (string, error) { return "ok", nil }),
	)
	for _, tc := range []struct {
		query, name string
		values      []string
		status      int
	}{
		{"", "", nil, 200},
		{"", "Authorization", []string{"Bearer abc-._~+/=="}, 200},
		{"", "Authorization", []string{"Bearer secret", "Bearer other"}, 401},
		{"", "Authorization", []string{"Bearer secret,other"}, 401},
		{"", "Authorization", []string{"Bearer secret=more"}, 401},
		{"", "X-Key", []string{"secret", "other"}, 401},
		{"", "X-Key", []string{"secret, other"}, 401},
		{"?key=secret&%6bey=other", "", nil, 401},
	} {
		req := httptest.NewRequest("GET", "/"+tc.query, nil)
		for _, value := range tc.values {
			req.Header.Add(tc.name, value)
		}
		next := http.HandlerFunc(
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
		)
		handlers := []http.Handler{api}
		if tc.name == "Authorization" {
			handlers = append(handlers, auth.RequireBearer()(next))
		} else if tc.name == "X-Key" {
			handlers = append(handlers, auth.RequireAPIKey(tc.name)(next))
		}
		for _, h := range handlers {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.status || strings.Contains(w.Body.String(), "secret") {
				t.Errorf("%+v: %d %s", tc, w.Code, w.Body.String())
			}
		}
	}
}

func TestMultipartResourceLimits(t *testing.T) {
	type upload struct {
		Form struct {
			File *multipart.FileHeader `form:"file"`
		}
	}
	api := mustBuild(
		t,
		aku.Config{MaxMultipartMemory: 1},
		aku.Post("/", func(context.Context, upload) (string, error) { return "ok", nil }),
	)
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	part, err := m.CreateFormFile("file", "test.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(part, strings.Repeat("x", 2048)); err != nil {
		t.Fatal(err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		limit  int64
		status int
	}{
		{"bounded", 4096, 200}, {"chunked", 1024, 413}, {"unavailable", 4096, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			dest := dir
			if tc.status == 500 {
				dest = filepath.Join(dir, "private-missing-dir")
			}
			for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
				t.Setenv(name, dest)
			}
			srv := httptest.NewServer(
				middleware.BodySizeLimit(
					middleware.BodySizeLimitConfig{MaxBodyBytes: tc.limit},
				)(
					api,
				),
			)
			defer srv.Close()
			req, err := http.NewRequest(
				"POST",
				srv.URL,
				io.NopCloser(bytes.NewReader(body.Bytes())),
			)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", m.FormDataContentType())
			res, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tc.status || bytes.Contains(data, []byte("private-missing-dir")) {
				t.Fatalf("got %d: %s", res.StatusCode, data)
			}
			srv.Close()
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("leftover uploads: %v (%v)", entries, err)
			}
		})
	}
}
