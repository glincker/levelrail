package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestMailBackupScheduleSetKeepsUnchangedFields(t *testing.T) {
	var sent apiclient.MailBackupScheduleInput
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/mail/backup-schedule" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Method == http.MethodPut {
			if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
				t.Error(err)
			}
		}
		_ = json.NewEncoder(w).Encode(apiclient.MailBackupSchedule{App: "mail", Cron: "0 3 * * *", Keep: 7, MaxKeep: 30})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	args := []string{"mail", "backup", "schedule", "set", "--enable", "--api-url", srv.URL, "--json"}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d: %s", got, stderr.String())
	}
	want := apiclient.MailBackupScheduleInput{App: "mail", Enabled: true, Cron: "0 3 * * *", Keep: 7}
	if sent != want {
		t.Errorf("sent %+v, want %+v", sent, want)
	}
}

func TestMailBackupScheduleSetNeedsAChange(t *testing.T) {
	for _, extra := range [][]string{nil, {"--enable", "--disable"}} {
		var stdout, stderr bytes.Buffer
		args := append([]string{"mail", "backup", "schedule", "set", "--api-url", "http://127.0.0.1:0"}, extra...)
		if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got == exitOK {
			t.Errorf("%v: exit = %d, want a failure", extra, got)
		}
	}
}
