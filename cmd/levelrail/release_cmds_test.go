package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/rollback"
	"github.com/glincker/levelrail/internal/store"
)

func TestRunVersionJSONReportsSchema(t *testing.T) {
	var out bytes.Buffer
	if err := runVersion([]string{"--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var got versionInfo
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", out.String(), err)
	}
	want, err := store.MaxSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != want || got.Version == "" {
		t.Fatalf("got %+v, want schema %d", got, want)
	}
}

func TestParseRollbackFlags(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"valid", []string{"--to", "v1.2.3", "--dry-run"}, ""},
		{"missing target", []string{"--dry-run"}, "invalid flags"},
		{"path traversal rejected", []string{"--to", "../../etc/passwd"}, "not a release version"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseRollbackFlags(tc.args, &bytes.Buffer{})
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestEnvFromSystemctl(t *testing.T) {
	cases := []struct {
		name, out, key, want string
	}{
		{"present", "APP_DATA_DIR=/var/lib/x APP_HTTP_ADDR=127.0.0.1:18080 APP_INGRESS_HTTP_ADDR=:8088\n", "APP_HTTP_ADDR", "127.0.0.1:18080"},
		{"quoted field", `"APP_HTTP_ADDR=:9090" FOO=bar`, "APP_HTTP_ADDR", ":9090"},
		{"absent", "FOO=bar BAZ=1", "APP_HTTP_ADDR", ""},
		{"empty output", "", "APP_HTTP_ADDR", ""},
		{"prefix is not a match", "XAPP_HTTP_ADDR=:1", "APP_HTTP_ADDR", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := envFromSystemctl(tc.out, tc.key); got != tc.want {
				t.Fatalf("envFromSystemctl(%q, %q) = %q, want %q", tc.out, tc.key, got, tc.want)
			}
		})
	}
}

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    []string
		wantErr bool
	}{
		{"plain", "systemctl stop levelrail", []string{"systemctl", "stop", "levelrail"}, false},
		{"extra spaces", "  docker   stop  app ", []string{"docker", "stop", "app"}, false},
		{"shell operators stay literal args", "echo a && rm -rf /", []string{"echo", "a", "&&", "rm", "-rf", "/"}, false},
		{"empty", "   ", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := splitCommand(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if strings.Join(got, "\x00") != strings.Join(tc.want, "\x00") {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPrintPlanNamesRestoreFlagWhenRequired(t *testing.T) {
	p := rollback.Plan{CurrentVersion: "v1.7.2", RestoreRequired: true,
		Command:        "sudo levelrail rollback --to v1.7.1",
		RestoreCommand: "sudo levelrail rollback --to v1.7.1 --restore-backup snap.db --confirm-data-loss snap.db"}
	var out bytes.Buffer
	if err := printPlan(&out, p, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "apply: sudo levelrail rollback --to v1.7.1 --restore-backup snap.db") {
		t.Errorf("hint omits --restore-backup:\n%s", out.String())
	}
}

func TestRunRollbackDryRun_SkipsIntegrityCheck(t *testing.T) {
	ctx := context.Background()
	dir, relDir := t.TempDir(), t.TempDir()
	live := filepath.Join(dir, storeFilename)
	st, err := store.Open(ctx, live)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	damageUnrelatedPage(t, live)
	exe, err := executablePath()
	if err != nil {
		t.Fatal(err)
	}
	schema, err := store.MaxSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "old")
	if err := os.WriteFile(bin, []byte("old release"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rollback.Retain(relDir, filepath.Base(exe), "v1.0.0", bin, schema, time.Now()); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runRollback(ctx, []string{"--to", "v1.0.0", "--dry-run", "--json", "--releases-dir", relDir}, dir, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	var plan rollback.Plan
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatalf("decode %q: %v", out.String(), err)
	}
	if plan.CurrentSchemaVersion != schema {
		t.Fatalf("current schema = %d, want %d", plan.CurrentSchemaVersion, schema)
	}
}

// damageUnrelatedPage makes live fail integrity_check while its schema version stays readable.
func damageUnrelatedPage(t *testing.T, live string) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+live)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, q := range []string{`CREATE TABLE damaged (n INTEGER)`, `PRAGMA wal_checkpoint(TRUNCATE)`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	var root, size int64
	if err := db.QueryRowContext(ctx, `SELECT rootpage, page_size FROM sqlite_schema, pragma_page_size WHERE name = 'damaged'`).Scan(&root, &size); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(live, os.O_WRONLY, 0) //nolint:gosec // path inside the test's temp dir
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteAt(make([]byte, size), (root-1)*size); err != nil {
		t.Fatal(err)
	}
	if _, err := rollback.DBSchemaVersion(ctx, live); err == nil {
		t.Fatal("fixture passes integrity_check")
	}
}
