package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_RehydrateRunOnlyFailed(t *testing.T) {
	var gotBody struct {
		OnlyFailed bool `json:"only_failed"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(`{"state":"partial"}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"control-plane", "rehydrate", "run", "--only-failed", "--yes", "--no-wait", "--api-url", srv.URL}, &stdout, &stderr, envMap())

	if got != exitCheckFailed {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitCheckFailed, stderr.String())
	}
	if !gotBody.OnlyFailed {
		t.Error("only_failed = false, want true")
	}
	if !strings.Contains(stderr.String(), "rehydrate run --only-failed --yes") {
		t.Errorf("stderr = %q, want the retry command", stderr.String())
	}
}
