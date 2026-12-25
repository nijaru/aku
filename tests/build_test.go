package aku_test

import (
	"testing"

	"github.com/nijaru/aku"
)

func mustBuild(t testing.TB, c aku.Config, routes ...aku.Route) *aku.API {
	t.Helper()
	api, err := aku.Build(c, routes...)
	if err != nil {
		t.Fatal(err)
	}
	return api
}
