package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestHostFactsOutputStripsTerminalEscapes(t *testing.T) {
	const bad = "x\x1b]52;c;aGk=\x07"
	var facts apiclient.HostFacts
	raw, _ := json.Marshal(map[string]any{
		"failed_services": map[string]any{"supported": true, "failed": []map[string]string{{"name": bad, "description": bad, "command": bad}}},
		"conntrack":       map[string]any{"supported": true, "warn": true, "fix": bad},
		"zombies":         map[string]any{"supported": true, "total": 1, "parents": []map[string]any{{"name": bad, "container": bad, "advice": bad, "count": 1, "pid": 2}}},
	})
	if err := json.Unmarshal(raw, &facts); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printCrashFacts(&out, facts)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"path": bad, "folders": []map[string]any{{"path": bad, "bytes": 1}}})
	}))
	t.Cleanup(srv.Close)
	var errb bytes.Buffer
	if code := runSystemDiskFolders("cli", []string{"--api-url", srv.URL}, &out, &errb, importEnv(map[string]string{"APP_API_TOKEN": "cp-token"})); code != exitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if strings.ContainsAny(out.String(), "\x1b\x07") {
		t.Fatalf("raw control bytes in output: %q", out.String())
	}
}
