package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsRehearseWaitsAndFailsForCI(t *testing.T) {
	const base = "/api/v1/apps/web/migration-rehearsals"
	var sent map[string]any
	result := `{"id":"reh1","database":"main","status":"failed","reason":"the migration command exited with code 3","exit_code":3,"output":"boom","finished_at":"2026-12-24T00:00:00.000Z"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST " + base:
			_ = json.NewDecoder(r.Body).Decode(&sent)
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"reh1","database":"main","status":"copying"}`))
		case "GET " + base + "/reh1":
			_, _ = w.Write([]byte(result))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	rehearse := func() (string, int) {
		var out, errOut bytes.Buffer
		code := run("levelrail-cli-test", []string{"apps", "rehearse", "web", "--image", "acme/web:2", "--skip-env", "A, B", "--poll", "1ms", "--api-url", srv.URL}, &out, &errOut, envMap())
		return out.String(), code
	}
	if out, code := rehearse(); code != exitDeployFailed || !strings.Contains(out, "boom") || !strings.Contains(out, "code 3") {
		t.Fatalf("failed run = %d %q", code, out)
	}
	if skip, _ := sent["skip_env"].([]any); sent["image"] != "acme/web:2" || len(skip) != 2 || skip[1] != "B" {
		t.Fatalf("request = %v", sent)
	}
	result = `{"id":"reh1","database":"main","status":"passed","exit_code":0,"finished_at":"2026-12-24T00:00:00.000Z"}`
	if out, code := rehearse(); code != exitOK || !strings.Contains(out, "passed") {
		t.Fatalf("passed run = %d %q", code, out)
	}
}
