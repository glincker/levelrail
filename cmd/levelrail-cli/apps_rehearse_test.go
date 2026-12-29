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

func TestAppsRehearseFromBackupNeedsARealRestore(t *testing.T) {
	var sent map[string]any
	drill := `{"id":"bkd1","status":"passed","restore_ok":true,"duration_ms":1200}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/apps/web/migration-rehearsals":
			_ = json.NewDecoder(r.Body).Decode(&sent)
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"database":"main","drill_id":"bkd1","network":"none"}`))
		case "GET /api/v1/backups/drills/bkd1":
			_, _ = w.Write([]byte(drill))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	rehearse := func(extra ...string) (string, int) {
		var out, errOut bytes.Buffer
		args := append([]string{"apps", "rehearse", "web", "--from-backup", "--poll", "1ms", "--api-url", srv.URL}, extra...)
		code := run("levelrail-cli-test", args, &out, &errOut, envMap())
		return out.String(), code
	}
	if out, code := rehearse(); code != exitOK || !strings.Contains(out, "restored") || sent["source"] != "backup" {
		t.Fatalf("passed drill = %d %q, request %v", code, out, sent)
	}
	drill = `{"id":"bkd1","status":"passed","restore_ok":false}`
	if _, code := rehearse(); code != exitDeployFailed {
		t.Fatalf("integrity only drill = %d, want failure", code)
	}
	sent = nil
	if _, code := rehearse("--command", "x"); code == exitOK || sent != nil {
		t.Fatalf("a run flag was sent: %d %v", code, sent)
	}
}
