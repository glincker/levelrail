package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDoctorSelftestDeploy(t *testing.T) {
	var deleted bool
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("POST /api/v1/apps", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"name": "x"})
	})
	mux.HandleFunc("GET /api/v1/apps/{name}/status", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"outcome": "healthy"})
	})
	mux.HandleFunc("GET /api/v1/apps/{name}/urls", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"addresses": []map[string]any{{"url": srv.URL + "/app"}}})
	})
	mux.HandleFunc("GET /app", func(_ http.ResponseWriter, _ *http.Request) {})
	mux.HandleFunc("DELETE /api/v1/apps/{name}", func(w http.ResponseWriter, _ *http.Request) {
		deleted = true
		reply(w, map[string]any{"status": "deleted"})
	})

	// The later backup and domain steps skip: nothing is configured for them.
	mux.HandleFunc("GET /api/v1/backup-targets", func(w http.ResponseWriter, _ *http.Request) { reply(w, []any{}) })
	mux.HandleFunc("GET /api/v1/settings/ingress/https", func(w http.ResponseWriter, _ *http.Request) { reply(w, map[string]any{}) })

	var stdout, stderr bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	code := run("lr", []string{"doctor", "selftest", "--yes", "--json", "--api-url", srv.URL, "--token", "t"}, &stdout, &stderr, env)
	var rep selftestReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("%v: %s %s", err, stdout.String(), stderr.String())
	}
	if code != exitOK || !rep.OK || len(rep.Steps) == 0 || rep.Steps[0].Status != selftestPass || !deleted {
		t.Fatalf("code=%d deleted=%v report=%+v", code, deleted, rep)
	}
}
