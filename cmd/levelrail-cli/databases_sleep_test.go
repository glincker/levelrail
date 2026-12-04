package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDatabasesSleepVerbs(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte(`{"name":"main","sleeping":true,"blockers":[]}`))
	}))
	defer srv.Close()
	for _, args := range [][]string{{"sleep", "main"}, {"sleep", "status", "main"}, {"wake", "main"}} {
		out, _ := runCLIExpectOK(t, append(append([]string{"databases"}, args...), "--api-url", srv.URL))
		if !strings.Contains(out, "main: asleep") {
			t.Fatalf("%v output = %q", args, out)
		}
	}
	want := "POST /api/v1/databases/main/sleep/now,GET /api/v1/databases/main/sleep,POST /api/v1/databases/main/sleep/wake"
	if strings.Join(got, ",") != want {
		t.Fatalf("calls = %v", got)
	}
}
