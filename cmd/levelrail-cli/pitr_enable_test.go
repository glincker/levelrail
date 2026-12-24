package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_PITREnable_EmptyCronSaysCleared(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	for cron, want := range map[string]string{"": "schedule cleared, PITR unchanged", "0 3 * * *": "restore enabled"} {
		var stdout, stderr bytes.Buffer
		args := []string{"pitr", "enable", "main", "--base-backup-cron", cron, "--api-url", srv.URL}
		if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
			t.Fatalf("exit = %d (stderr=%q)", got, stderr.String())
		}
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("cron %q: stdout = %q, want %q", cron, stdout.String(), want)
		}
	}
}
