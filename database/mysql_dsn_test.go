package database

import "testing"

func TestEnsureInterpolateParamsAppendsOnce(t *testing.T) {
	got := ensureInterpolateParams("user:pass@tcp(127.0.0.1:3306)/db?parseTime=true")
	want := "user:pass@tcp(127.0.0.1:3306)/db?parseTime=true&interpolateParams=true"
	if got != want {
		t.Fatalf("got %q", got)
	}
	already := "user:pass@tcp(127.0.0.1:3306)/db?interpolateParams=true"
	if ensureInterpolateParams(already) != already {
		t.Fatal("rewrote existing interpolateParams")
	}
	if ensureInterpolateParams("user:pass@tcp(127.0.0.1:3306)/db") !=
		"user:pass@tcp(127.0.0.1:3306)/db?interpolateParams=true" {
		t.Fatal("did not add query string")
	}
}
