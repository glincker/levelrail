package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/experimental"
)

func TestPrintPluginDiagnosticsSaysWhyOutputIsHidden(t *testing.T) {
	code := 2
	var out bytes.Buffer
	printPluginDiagnostics(&out, "cli", apiclient.PluginDiagnostics{Name: "example", State: "enabled", Failures: 3, CapturedAt: "2026-10-17T12:00:00Z", ExitCode: &code, OutputWithheld: true})
	for _, want := range []string{"failures since last good start: 3", "exit code: 2", "captured at: 2026-10-17T12:00:00Z", "Output is hidden because this plugin had received a credential"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q: %s", want, out.String())
		}
	}
}

func TestPluginsTrustRemoveAsksOnlyInATerminal(t *testing.T) {
	experimental.Set(experimental.Plugins)
	restoreAllExperimental(t)
	oldTTY := composeRestoreIsTTY
	t.Cleanup(func() { composeRestoreIsTTY = oldTTY })
	hasUses, removed := true, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete:
			removed++
			w.WriteHeader(http.StatusNoContent)
		case hasUses:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(apiclient.PluginKeyUses{Plugins: []apiclient.PluginKeyUse{{Name: "example"}}, Fingerprint: "ab"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	args := []string{"plugins", "trust", "remove", "ed25519:ab", "--api-url", srv.URL, "--token", "t"}

	composeRestoreIsTTY = func(io.Reader) bool { return false }
	if _, stderr := runCLIExpectOK(t, args); removed != 1 || !strings.Contains(stderr, "example") {
		t.Fatalf("script use: removed %d, stderr %q", removed, stderr)
	}
	hasUses = false
	if _, stderr := runCLIExpectOK(t, args); removed != 2 || !strings.Contains(stderr, "could not check") {
		t.Fatalf("older server: removed %d, stderr %q", removed, stderr)
	}
	// The question itself cannot be answered here, so nothing may be removed.
	hasUses = true
	composeRestoreIsTTY = func(io.Reader) bool { return true }
	runCLIExpectValidationError(t, args)
	if removed != 2 {
		t.Fatal("the key was removed without an answer")
	}
}
