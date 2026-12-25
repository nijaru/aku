package aku

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nijaru/aku/internal/bind"

	"github.com/nijaru/aku/auth"
	"github.com/nijaru/aku/problem"
)

type requestPlanQueryInput struct {
	Query struct {
		Token string `query:"token"`
	}
}

type requestPlanValidatedInput struct {
	Query struct {
		Token string `query:"token" validate:"min=3" msg:"token too short"`
	}
}

type requestPlanBodyInput struct {
	Body struct {
		Name string `json:"name"`
	}
}

type requestPlanAuthInput struct {
	Auth struct {
		Token auth.Bearer
	}
}

func bindRequestPlan[In any](
	t *testing.T,
	plan *requestPlan[In],
	app *policy,
	labels requestFailureLabels,
	method, target string,
) (In, *httptest.ResponseRecorder) {
	t.Helper()
	req := httptest.NewRequest(method, target, http.NoBody)
	rec := httptest.NewRecorder()
	in, ok := plan.bindAndValidate(app, rec, req, labels)
	if !ok {
		var zero In
		return zero, rec
	}
	return in, rec
}

func TestRequestPlanBindSuccess(t *testing.T) {
	app := &policy{}
	plan, err := newRequestPlan[requestPlanQueryInput](app, nil)
	if err != nil {
		t.Fatal(err)
	}

	in, rec := bindRequestPlan(t, plan, app, httpRequestLabels, http.MethodGet, "/?token=secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected no response written, got %d: %s", rec.Code, rec.Body.String())
	}
	if in.Query.Token != "secret" {
		t.Fatalf("expected token %q, got %q", "secret", in.Query.Token)
	}
}

func TestRequestPlanReleaseZeroesPooledInput(t *testing.T) {
	app := &policy{}
	plan, err := newRequestPlan[requestPlanQueryInput](app, nil)
	if err != nil {
		t.Fatal(err)
	}

	pooled := plan.acquire()
	pooled.ptr.Query.Token = "secret"
	plan.release(pooled)

	if got := plan.acquire().ptr.Query.Token; got != "" {
		t.Fatalf("expected pooled input to be zeroed, got %q", got)
	}
}

func TestRequestPlanExtractionFailureIs422(t *testing.T) {
	app := &policy{}
	// String query fields are required by the binder.
	plan, err := newRequestPlan[requestPlanQueryInput](app, nil)
	if err != nil {
		t.Fatal(err)
	}

	_, rec := bindRequestPlan(t, plan, app, httpRequestLabels, http.MethodGet, "/")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Request extraction or validation failed") {
		t.Fatalf("expected extraction title in body, got %s", rec.Body.String())
	}
}

func TestRequestPlanWebsocketLabels(t *testing.T) {
	app := &policy{}
	plan, err := newRequestPlan[requestPlanQueryInput](app, nil)
	if err != nil {
		t.Fatal(err)
	}

	_, rec := bindRequestPlan(t, plan, app, websocketHandshakeLabels, http.MethodGet, "/")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Handshake extraction failed") {
		t.Fatalf("expected handshake title in body, got %s", rec.Body.String())
	}
}

func TestRequestPlanValidatorFailureUsesCustomMessage(t *testing.T) {
	app := &policy{validator: NewValidator()}
	plan, err := newRequestPlan[requestPlanValidatedInput](app, nil)
	if err != nil {
		t.Fatal(err)
	}

	_, rec := bindRequestPlan(t, plan, app, httpRequestLabels, http.MethodGet, "/?token=ab")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Input validation failed") ||
		!strings.Contains(rec.Body.String(), "token too short") {
		t.Fatalf("expected validation title and custom message, got %s", rec.Body.String())
	}
}

func TestRequestPlanUnsupportedMediaTypeIs415(t *testing.T) {
	app := &policy{}
	plan, err := newRequestPlan[requestPlanBodyInput](app, nil)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	if _, ok := plan.bindAndValidate(app, rec, req, httpRequestLabels); ok {
		t.Fatal("expected bind to fail")
	}
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRequestPlanMaxBytesIs413(t *testing.T) {
	app := &policy{bindConfig: bind.Config{MaxBodyBytes: 8}}
	plan, err := newRequestPlan[requestPlanBodyInput](app, nil)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"toolong"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	if _, ok := plan.bindAndValidate(app, rec, req, httpRequestLabels); ok {
		t.Fatal("expected bind to fail")
	}
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRequestPlanAuthFailureIs401WithChallenge(t *testing.T) {
	app := &policy{}
	plan, err := newRequestPlan[requestPlanAuthInput](app, nil)
	if err != nil {
		t.Fatal(err)
	}

	_, rec := bindRequestPlan(t, plan, app, httpRequestLabels, http.MethodGet, "/")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
		t.Fatalf("expected Bearer challenge, got %q", got)
	}
}

func TestWriteBindErrorNonBindErrors(t *testing.T) {
	app := &policy{}

	rec := httptest.NewRecorder()
	writeBindError(app, rec, httptest.NewRequest(http.MethodGet, "/", nil), errTestPlain, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for plain error, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	writeBindError(
		app,
		rec,
		httptest.NewRequest(http.MethodGet, "/", nil),
		problem.NotFound("gone"),
		"",
	)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected problem status passthrough, got %d", rec.Code)
	}
}

var errTestPlain = errString("boom")

type errString string

func (e errString) Error() string { return string(e) }
