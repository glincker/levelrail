package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsUpdateIconSendsIconAndClears(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			got = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&got)
		}
		_, _ = w.Write([]byte(`{"name":"web","image":"nginx","icon":"redis"}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "update", "web", "--icon", "redis", "--api-url", srv.URL})
	if got["icon"] != "redis" {
		t.Fatalf("PUT icon = %v, want redis", got["icon"])
	}
	if !strings.Contains(stdout, "icon set to redis") {
		t.Fatalf("stdout = %q", stdout)
	}

	runCLIExpectOK(t, []string{"apps", "update", "web", "--icon", "", "--api-url", srv.URL})
	if v, ok := got["icon"]; !ok || v != "" {
		t.Fatalf("clear must send icon as empty string, got %v present=%v", v, ok)
	}
}
