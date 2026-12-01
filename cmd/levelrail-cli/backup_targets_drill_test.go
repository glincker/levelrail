package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_BackupTargetsDrillPrintsDeleteWarning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"bytes":256,"cleaned_up":true,"checksum_ok":true,"delete_allowed":true,"warning":"these credentials can delete objects"}`))
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"backup-targets", "drill", "bkt_1", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitOK || !strings.Contains(stdout.String(), "warning: these credentials can delete objects") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", got, stdout.String(), stderr.String())
	}
}
