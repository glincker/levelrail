package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_RegistriesDockerHubTags(t *testing.T) {
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"image":"library/nginx","authenticated":false,"tags":[{"name":"1.27","size_bytes":50000000,"updated_at":"2026-11-01T00:00:00Z","architectures":[]}],"has_more":true,"pull_limit":{"authenticated":false,"known":true,"limit":100,"remaining":7,"window_seconds":21600,"source":"1.2.3.4","low":true,"warn_percent":20}}`))
	}))
	defer srv.Close()

	out, _ := runCLIExpectOK(t, []string{"registries", "dockerhub", "tags", "nginx", "--q", "1.2", "--limit", "5", "--api-url", srv.URL})
	if gotPath != "/api/v1/registries/dockerhub/tags" || gotQuery != "image=nginx&limit=5&q=1.2" {
		t.Errorf("path=%q query=%q", gotPath, gotQuery)
	}
	for _, want := range []string{"1.27", "50.0 MB", "more tags exist", "7 of 100"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q: %s", want, out)
		}
	}
}
