package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestSelftestBackupStep(t *testing.T) {
	targets := []map[string]any{}
	var deleted bool
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /api/v1/backup-targets", func(w http.ResponseWriter, _ *http.Request) { reply(w, targets) })
	mux.HandleFunc("POST /api/v1/databases", func(w http.ResponseWriter, _ *http.Request) { reply(w, map[string]any{}) })
	mux.HandleFunc("GET /api/v1/databases/{name}/provision", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"status": "ready"})
	})
	mux.HandleFunc("POST /api/v1/databases/{name}/backups", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"id": "b1", "status": "running"})
	})
	mux.HandleFunc("GET /api/v1/databases/{name}/backups", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, []map[string]any{{"id": "b1", "status": "succeeded"}})
	})
	mux.HandleFunc("POST /api/v1/databases/{name}/restore-test", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"id": "d1", "status": "running"})
	})
	mux.HandleFunc("GET /api/v1/databases/{name}/restore-test", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"id": "d1", "status": "passed"})
	})
	mux.HandleFunc("DELETE /api/v1/databases/{name}", func(w http.ResponseWriter, _ *http.Request) {
		deleted = true
		reply(w, map[string]any{})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	opts := selftestOptions{prog: "lr", yes: true, lookupEnv: func(string) (string, bool) { return "", false }}
	c := cliCall{client: apiclient.NewClient(srv.URL, "t")}

	rep := runSelftest(context.Background(), []selftestStep{selftestBackupStep(c, opts)})
	if rep.Steps[0].Status != selftestSkipped || rep.Steps[0].Fix == "" || deleted {
		t.Fatalf("no target: %+v", rep)
	}
	targets = []map[string]any{{"id": "t1", "endpoint": "https://s3.example.com"}}
	rep = runSelftest(context.Background(), []selftestStep{selftestBackupStep(c, opts)})
	if !rep.OK || rep.Steps[0].Status != selftestPass || !deleted {
		t.Fatalf("with target: %+v deleted=%v", rep, deleted)
	}
}
