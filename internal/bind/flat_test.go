package bind

import (
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func compileError[T any]() error { _, _, err := Compile[T](nil); return err }

func TestFlatInput(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}
	type input struct {
		ID      int      `path:"id"`
		Query   *int     `          query:"limit" validate:"min=0" msg:"bad limit" example:"5"`
		Trace   *string  `                                                                     header:"X-Trace"`
		Session *int     `                                                                                      cookie:"session"`
		Token   *string  `                                                                                                       auth:"bearer"`
		Key     *string  `                                                                                                       auth:"X-Key"`
		Data    *payload `                                                                                                                     body:""`
	}
	extract, schema, err := Compile[input](nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Parameter{
		{Name: "id", In: "path", Type: reflect.TypeFor[int](), Required: true},
		{
			Name:     "limit",
			In:       "query",
			Type:     reflect.TypeFor[*int](),
			Validate: "min=0",
			Message:  "bad limit",
			Example:  "5",
		},
		{Name: "X-Trace", In: "header", Type: reflect.TypeFor[*string]()},
		{Name: "session", In: "cookie", Type: reflect.TypeFor[*int]()},
	}
	if !reflect.DeepEqual(schema.Parameters, want) || schema.Body != reflect.TypeFor[*payload]() ||
		schema.BodyRequired ||
		len(schema.Auth) != 2 ||
		schema.Auth[0].Required ||
		schema.Auth[1].ParamName != "X-Key" {
		t.Fatalf("schema: %+v", schema)
	}
	cfg := &Config{StrictQuery: true, StrictHeader: true, StrictJSON: true}
	r := httptest.NewRequest("POST", "/42?limit=0", strings.NewReader(`{"name":"Ada"}`))
	r.SetPathValue("id", "42")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Trace", "abc")
	r.Header.Set("Cookie", "session=7")
	r.Header.Set("Authorization", "Bearer xyz")
	r.Header.Set("X-Key", "key")
	var got input
	if err := extract(t.Context(), r, &got, reflect.ValueOf(&got).Elem(), cfg); err != nil {
		t.Fatal(err)
	}
	if got.ID != 42 || got.Query == nil || *got.Query != 0 || got.Trace == nil ||
		*got.Trace != "abc" ||
		got.Session == nil ||
		*got.Session != 7 ||
		got.Token == nil ||
		*got.Token != "xyz" ||
		got.Key == nil ||
		*got.Key != "key" ||
		got.Data == nil ||
		got.Data.Name != "Ada" {
		t.Fatalf("input: %+v", got)
	}
	r = httptest.NewRequest("POST", "/42", nil)
	r.SetPathValue("id", "42")
	var omitted input
	if err := extract(t.Context(), r, &omitted, reflect.ValueOf(&omitted).Elem(), cfg); err != nil ||
		omitted != (input{ID: 42}) {
		t.Fatalf("omitted: %+v, %v", omitted, err)
	}
}

func TestFlatAndNestedQuery(t *testing.T) {
	type input struct {
		Query struct {
			Page int `query:"page"`
		}
		Tags  []string `query:"tag"`
		Limit *int     `query:"limit" aku:"required"`
	}
	extract, s, err := Compile[input](nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Parameters) != 3 || !s.Parameters[2].Required {
		t.Fatalf("schema: %+v", s)
	}
	for _, suffix := range []string{"", "&limit=bad", "&limit=2"} {
		var got input
		r := httptest.NewRequest("GET", "/?page=1&tag=a&tag=b"+suffix, nil)
		err := extract(
			t.Context(),
			r,
			&got,
			reflect.ValueOf(&got).Elem(),
			&Config{StrictQuery: true},
		)
		if suffix != "&limit=2" {
			var be *BindError
			if !errors.As(err, &be) || be.Source != "query" || be.Field != "limit" {
				t.Fatalf("%q: %v", suffix, err)
			}
		} else if err != nil || got.Query.Page != 1 || !reflect.DeepEqual(got.Tags, []string{"a", "b"}) || got.Limit == nil || *got.Limit != 2 {
			t.Fatalf("input: %+v, %v", got, err)
		}
	}
}

func TestInvalidFlatInput(t *testing.T) {
	for name, err := range map[string]error{
		"conflicting tags": compileError[struct {
			ID int `path:"id" query:"id"`
		}](),
		"multiple bodies": compileError[struct {
			Body string
			Data string `body:""`
		}](),
		"form and body": compileError[struct {
			Form struct{}
			Data string `body:""`
		}](),
		"bad auth": compileError[struct {
			Key *int `auth:"bearer"`
		}](),
		"bad query": compileError[struct {
			Value *chan int `query:"v"`
		}](),
		"bad cookie": compileError[struct {
			Value []int `cookie:"v"`
		}](),
	} {
		if err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
