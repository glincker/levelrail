package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestBackupProtectIncomplete(t *testing.T) {
	ok := apiclient.BackupProtectReport{Items: []apiclient.BackupProtectItem{{Status: "created"}, {Status: "pending_approval"}}}
	if backupProtectIncomplete(ok) {
		t.Fatal("created and held items are not a failure")
	}
	ok.Items = append(ok.Items, apiclient.BackupProtectItem{Status: "denied"})
	if !backupProtectIncomplete(ok) {
		t.Fatal("a denied item must fail the command")
	}
}

func TestBackupsProtectRunNowReportsEachRun(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/backups/protect":
			_, _ = w.Write([]byte(`{"applied":true,"target":{"id":"t1"},"items":[` +
				`{"action":"schedule","kind":"database","name":"pg","status":"created"},` +
				`{"action":"schedule","kind":"volume","app_name":"web","name":"data","status":"created"}]}`))
		case "/api/v1/databases/pg/backups":
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"b1"}`))
		default:
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"volume is busy"}`))
		}
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	code := runBackupsProtect("lr", []string{"--run-now", "--api-url", srv.URL, "--token", "x"}, &stdout, &stderr,
		func(string) (string, bool) { return "", false })
	if code != exitCheckFailed {
		t.Fatalf("exit = %d, stderr %s", code, stderr.String())
	}
	for _, want := range []string{"started b1", "volume is busy"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("output missing %q:\n%s", want, stdout.String())
		}
	}
}
