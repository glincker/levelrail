package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Test stdin is not a terminal, so this covers scripts: --yes and no flag both send the DELETE.
func TestDashboardsDeleteScriptsKeepWorking(t *testing.T) {
	var deletes int
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodDelete {
			deletes++
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`[{"id":"d1","name":"one"}]`))
	}))
	defer api.Close()
	for _, args := range [][]string{
		{"dashboards", "delete", "d1"},
		{"dashboards", "delete", "d1", "--yes"},
	} {
		before := deletes
		var stdout, stderr bytes.Buffer
		full := append(append([]string{}, args...), "--token", "t", "--api-url", api.URL)
		if code := run("levelrail-cli-test", full, &stdout, &stderr, envMap()); code != exitOK || deletes != before+1 {
			t.Fatalf("%v: code %d, deletes %d, stderr %s", args, code, deletes-before, stderr.String())
		}
	}
}
