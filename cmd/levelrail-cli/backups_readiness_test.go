package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_BackupsReadiness(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/backups/readiness" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"verdict":"at_risk","summary":{"total":1,"at_risk":1,"without_loss_window":1},"resources":[
			{"kind":"database","name":"orders","verdict":"at_risk","off_box":"none","reasons":[{"code":"no_off_box","text":"no backup is stored away from this server"}]}]}`)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", []string{"backups", "readiness", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d (stderr=%q)", got, stderr.String())
	}
	for _, want := range []string{"recovery readiness: at risk", "orders", "unknown", "no backup is stored away"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout.String())
		}
	}
	if got := run("levelrail-cli-test", []string{"backups", "readiness", "--check", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitCheckFailed {
		t.Fatalf("--check exit = %d", got)
	}
}
