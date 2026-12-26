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
)

func TestRun_BackupsRestorePick(t *testing.T) {
	oldTTY, oldCI := restorePickIsTTY, ciMode
	defer func() { restorePickIsTTY, ciMode = oldTTY, oldCI }()

	cases := []struct {
		name, input string
		args        []string
		tty, ci     bool
		want        string
	}{
		{name: "pick then typed name", input: "2\nmain\n", tty: true, want: "bkh_old"},
		{name: "empty input cancels", input: "\n", tty: true},
		{name: "wrong typed name", input: "1\nnope\n", tty: true},
		{name: "wrong --confirm", input: "1\n", args: []string{"--confirm", "nope"}, tty: true},
		{name: "not a terminal", input: "1\nmain\n"},
		{name: "CI", input: "1\nmain\n", tty: true, ci: true},
		{name: "--json", input: "1\nmain\n", args: []string{"--json"}, tty: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var restored string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost {
					var body apiclient.TriggerRestoreRequest
					_ = json.NewDecoder(r.Body).Decode(&body)
					restored = body.BackupID
					w.WriteHeader(http.StatusAccepted)
					_ = json.NewEncoder(w).Encode(apiclient.RestoreHistoryResource{ID: "rst_1", Status: "running"})
					return
				}
				_ = json.NewEncoder(w).Encode([]apiclient.BackupHistoryResource{
					{ID: "bkh_old", Status: "succeeded", StartedAt: "2026-01-01T00:00:00Z"},
					{ID: "bkh_bad", Status: "failed", StartedAt: "2026-01-03T00:00:00Z"},
					{ID: "bkh_new", Status: "succeeded", StartedAt: "2026-01-02T00:00:00Z"},
				})
			}))
			defer srv.Close()

			ciMode = tc.ci
			restorePickIsTTY = func(io.Reader) bool { return tc.tty }
			args := append([]string{"main", "--api-url", srv.URL}, tc.args...)
			var stdout, stderr bytes.Buffer
			code := runBackupsRestore("levelrail-cli-test", args, &stdout, &stderr, envMap(), strings.NewReader(tc.input))
			if restored != tc.want || (code == exitOK) != (tc.want != "") {
				t.Fatalf("exit %d, restored %q, want %q (stderr %q)", code, restored, tc.want, stderr.String())
			}
		})
	}
}
