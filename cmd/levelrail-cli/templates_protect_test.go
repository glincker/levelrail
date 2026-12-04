package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTemplatesInstall_DryRunOnlyCallsPlan(t *testing.T) {
	var posted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		posted = append(posted, r.URL.Path)
		_, _ = w.Write([]byte(`{"name":"wiki","services":["wiki-db"],"protection":{"target_gap":"no backup target is configured","items":[{"kind":"volume","app":"wiki-db","name":"data","status":"gap"}]}}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"templates", "install", "wikijs", "--dry-run", "--api-url", srv.URL, "--token", "t"})
	if len(posted) != 1 || posted[0] != "/api/v1/service-templates/wikijs/install/plan" {
		t.Fatalf("posted = %v", posted)
	}
	for _, want := range []string{"nothing was installed", "no backup target is configured", "wiki-db/data"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output misses %q: %s", want, stdout)
		}
	}
}
