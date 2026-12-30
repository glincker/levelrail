package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_BackupsList(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]backupHistoryResource{
			{ID: "bkp_1", DatabaseName: "main", TargetID: "tgt_1", Status: "succeeded", StartedAt: "2026-08-15T00:00:00Z"},
		})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"backups", "list", "main", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotPath != "/api/v1/databases/main/backups" {
		t.Errorf("path = %q, want /api/v1/databases/main/backups", gotPath)
	}
	if !strings.Contains(stdout.String(), "bkp_1") {
		t.Errorf("stdout = %q, want the backup id listed", stdout.String())
	}
}

func TestRun_BackupsList_Pagination(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]backupHistoryResource{})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{
		"backups", "list", "main",
		"--limit", "2", "--before", "2026-08-15T00:00:00Z",
		"--api-url", srv.URL,
	}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotQuery != "before=2026-08-15T00%3A00%3A00Z&limit=2" {
		t.Errorf("query = %q, want limit and before both forwarded", gotQuery)
	}
}

func TestRun_BackupsList_NoName(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"backups", "list"}, &stdout, &stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
}

func TestRun_BackupsTrigger(t *testing.T) {
	var gotPath string
	var gotBody triggerBackupRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(backupHistoryResource{ID: "bkp_2", DatabaseName: "main", TargetID: gotBody.TargetID, Status: "running"})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"backups", "trigger", "main", "--target", "tgt_1", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotPath != "/api/v1/databases/main/backups" {
		t.Errorf("path = %q, want /api/v1/databases/main/backups", gotPath)
	}
	if gotBody.TargetID != "tgt_1" {
		t.Errorf("request target_id = %q, want tgt_1", gotBody.TargetID)
	}
	if !strings.Contains(stdout.String(), "bkp_2") {
		t.Errorf("stdout = %q, want the started backup id", stdout.String())
	}
}

func TestRun_BackupsTrigger_MissingTarget(t *testing.T) {
	srv := routeServer(t, map[string]any{"GET /api/v1/backup-targets": []map[string]string{}}, nil)
	stderr := runCLIExpectValidationError(t, cliArgs(srv, "backups", "trigger", "main"))
	if !strings.Contains(stderr, "no backup target is configured") {
		t.Errorf("stderr = %q, want a missing target error", stderr)
	}
}

func TestRun_Backups_Help(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"backups", "-h"}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d", got, exitOK)
	}
	if !strings.Contains(stdout.String(), "backups list") {
		t.Errorf("stdout = %q, want usage text", stdout.String())
	}
}

func TestRun_BackupsList_StatusAndSort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]backupHistoryResource{
			{ID: "bkp_a", Status: "failed", StartedAt: "2026-08-15T00:00:00Z"},
			{ID: "bkp_b", Status: "succeeded", StartedAt: "2026-08-14T00:00:00Z"},
			{ID: "bkp_c", Status: "succeeded", StartedAt: "2026-08-16T00:00:00Z"},
		})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"backups", "list", "main", "--status", "SUCCEEDED", "--sort", "-started_at", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d (stderr=%q)", got, stderr.String())
	}
	out := stdout.String()
	if strings.Contains(out, "bkp_a") || strings.Index(out, "bkp_c") > strings.Index(out, "bkp_b") {
		t.Errorf("stdout = %q, want succeeded rows newest first", out)
	}
}

func TestPrintBackupFailureHint(t *testing.T) {
	var out bytes.Buffer
	failed := backupHistoryResource{
		ID: "bkp_2", ResourceKind: "database", DatabaseName: "main", TargetID: "tgt_1", Status: "failed",
		FailureKind: "credentials", Guidance: "Update the access key.", StartedAt: "2026-08-16T00:00:00Z",
	}
	ok := backupHistoryResource{ID: "bkp_1", Status: "succeeded", StartedAt: "2026-08-15T00:00:00Z"}
	printBackupFailureHint(&out, "lr", []backupHistoryResource{ok, failed})
	for _, want := range []string{"bkp_2", "credentials", "Update the access key.", "lr backups trigger main --target tgt_1"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("hint = %q, missing %q", out.String(), want)
		}
	}
	out.Reset()
	ok.StartedAt = "2026-08-17T00:00:00Z"
	printBackupFailureHint(&out, "lr", []backupHistoryResource{ok, failed})
	if out.Len() != 0 {
		t.Errorf("hint = %q, want nothing once a newer attempt succeeded", out.String())
	}
}

func TestPrintBackupFailureHint_Volume(t *testing.T) {
	var out bytes.Buffer
	printBackupFailureHint(&out, "lr", []backupHistoryResource{{
		ID: "bkp_3", ResourceKind: "volume", ServiceName: "web", VolumeName: "data", TargetID: "tgt_1",
		Status: "failed", Guidance: "Free some space.", StartedAt: "2026-08-16T00:00:00Z",
	}})
	if want := "lr app-volume-backups trigger web data --target tgt_1"; !strings.Contains(out.String(), want) {
		t.Errorf("hint = %q, missing %q", out.String(), want)
	}
}
