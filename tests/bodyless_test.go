package aku_test

import (
	"context"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/nijaru/aku"
)

type unreadBody struct{ closes int }

func (*unreadBody) Read([]byte) (int, error) { panic("body must not be read") }
func (b *unreadBody) Close() error           { b.closes++; return nil }

func TestBodylessReaderOwnership(t *testing.T) {
	var body unreadBody
	api := mustBuild(
		t,
		aku.Config{},
		aku.Get(
			"/reader",
			func(context.Context, struct{}) (io.Reader, error) { return &body, nil },
			aku.WithStatus(204),
		),
		aku.Get(
			"/stream",
			func(context.Context, struct{}) (aku.Stream, error) { return aku.Stream{Reader: &body}, nil },
			aku.WithStatus(205),
		),
		aku.Get("/wrapped", func(context.Context, struct{}) (aku.Response[aku.Stream], error) {
			return aku.Response[aku.Stream]{Status: 304, Body: aku.Stream{Reader: &body}}, nil
		}),
	)
	for path, status := range map[string]int{"/reader": 204, "/stream": 205, "/wrapped": 304} {
		body.closes = 0
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != status || body.closes != 1 || rec.Body.Len() != 0 {
			t.Errorf(
				"%s: status=%d closes=%d body=%q",
				path,
				rec.Code,
				body.closes,
				rec.Body.String(),
			)
		}
	}
}
