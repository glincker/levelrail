package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestResolveVolumeRestoreConfirmation is a pure, table-driven test of
// the confirmation gate itself, mirroring TestResolveRestoreConfirmation
// (backups_restore_test.go) for the "<app>/<volume>" composite target.
func TestResolveVolumeRestoreConfirmation(t *testing.T) {
	tests := []struct {
		name        string
		appName     string
		volumeName  string
		confirmFlag string
		stdin       string
		wantErr     bool
	}{
		{name: "flag matches exactly", appName: "web", volumeName: "data", confirmFlag: "web/data", wantErr: false},
		{name: "flag mismatch refuses", appName: "web", volumeName: "data", confirmFlag: "web/cache", wantErr: true},
		{name: "interactive prompt matches", appName: "web", volumeName: "data", confirmFlag: "", stdin: "web/data\n", wantErr: false},
		{name: "interactive prompt mismatch refuses", appName: "web", volumeName: "data", confirmFlag: "", stdin: "not-web/data\n", wantErr: true},
		{name: "interactive prompt empty refuses", appName: "web", volumeName: "data", confirmFlag: "", stdin: "\n", wantErr: true},
		{name: "interactive prompt EOF refuses", appName: "web", volumeName: "data", confirmFlag: "", stdin: "", wantErr: true},
		{name: "case sensitive", appName: "Web", volumeName: "data", confirmFlag: "web/data", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			err := resolveVolumeRestoreConfirmation(tt.appName, tt.volumeName, tt.confirmFlag, strings.NewReader(tt.stdin), &stderr)
			if (err != nil) != tt.wantErr {
				t.Errorf("resolveVolumeRestoreConfirmation() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRun_AppVolumeBackupsRestore_MismatchedConfirmNeverCallsAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request to the API: %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"app-volume-backups", "restore", "web", "data", "--backup", "bkh_1", "--confirm", "wrong", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitValidation, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "does not match") {
		t.Errorf("stderr = %q, want a confirmation-mismatch error", stderr.String())
	}
}

func TestRun_AppVolumeBackupsRestore_ConfirmedCallsAPI(t *testing.T) {
	var gotPath string
	var gotBody triggerRestoreRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(restoreHistoryResource{ID: "rsh_1", ServiceName: "web", VolumeName: "data", BackupHistoryID: gotBody.BackupID, Status: "running"})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"app-volume-backups", "restore", "web", "data", "--backup", "bkh_1", "--confirm", "web/data", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotPath != "/api/v1/apps/web/volumes/data/restore" {
		t.Errorf("path = %q, want /api/v1/apps/web/volumes/data/restore", gotPath)
	}
	if gotBody.BackupID != "bkh_1" {
		t.Errorf("request backup_id = %q, want bkh_1", gotBody.BackupID)
	}
	if !strings.Contains(stdout.String(), "rsh_1") {
		t.Errorf("stdout = %q, want the started restore id", stdout.String())
	}
}

func TestRun_AppVolumeBackupsRestore_MissingBackupID(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"app-volume-backups", "restore", "web", "data", "--confirm", "web/data"}, &stdout, &stderr, envMap())
	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitValidation, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "--backup is required") {
		t.Errorf("stderr = %q, want a missing --backup error", stderr.String())
	}
}

func TestRun_AppVolumeBackupsRestore_MissingArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"app-volume-backups", "restore", "web"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
}

func TestRun_AppVolumeBackupsRestore_DryRunSendsNoPost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Path == "/api/v1/apps/web/volumes/data/backups/bkh_1/restore-preview" {
			_, _ = w.Write([]byte(`{"backup_id":"bkh_1","excluded_paths":["cache"],"delete":{"files":2,"bytes":9},"left_out":{"files":1,"bytes":4},"changes":[{"path":"bad\u001b[2Jname","change":"delete","size_bytes":5}]}`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"bkh_1","size_bytes":42,"started_at":"2026-12-01T00:00:00Z"}]`))
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	args := []string{"app-volume-backups", "restore", "web", "data", "--backup", "bkh_1", "--dry-run", "--json", "--api-url", srv.URL, "--token", "x"}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK || !strings.Contains(stdout.String(), `"dry_run": true`) {
		t.Fatalf("exit = %d stdout %q stderr %q", got, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), `"excluded_paths"`) {
		t.Fatalf("no file comparison in %q", stdout.String())
	}
	stdout.Reset()
	text := append(append([]string{}, args[:7]...), args[8:]...)
	if got := run("levelrail-cli-test", text, &stdout, &stderr, envMap()); got != exitOK || !strings.Contains(stdout.String(), "delete 2 files") || !strings.Contains(stdout.String(), "left out cache: 1 live files") {
		t.Fatalf("text exit = %d stdout %q", got, stdout.String())
	}
	if strings.Contains(stdout.String(), "\x1b") {
		t.Fatal("a file name reached the terminal unescaped")
	}
	args[5] = "missing"
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitAPIError {
		t.Fatalf("missing backup exit = %d, want %d", got, exitAPIError)
	}
}

func TestRun_AppVolumeBackupsRestore_ExcludedPathsNeedFlag(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			AcceptExcluded bool `json:"accept_excluded"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		if !body.AcceptExcluded {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"this backup left out cache","code":"backup_excluded_paths","excluded_paths":["cache"]}`))
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"rsh_1","status":"running"}`))
	}))
	defer srv.Close()

	args := []string{"app-volume-backups", "restore", "web", "data", "--backup", "bkh_1", "--confirm", "web/data", "--api-url", srv.URL, "--token", "x"}
	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got == exitOK {
		t.Fatalf("a refused restore exited 0, stdout %q", stdout.String())
	}
	for _, want := range []string{"left out cache", "--accept-excluded"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr = %q, want %q", stderr.String(), want)
		}
	}
	if got := run("levelrail-cli-test", append(args, "--accept-excluded"), &stdout, &stderr, envMap()); got != exitOK || !strings.Contains(stdout.String(), "rsh_1") {
		t.Fatalf("accepted exit = %d stdout %q stderr %q", got, stdout.String(), stderr.String())
	}
}
