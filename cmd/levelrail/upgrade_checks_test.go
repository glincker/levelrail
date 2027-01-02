package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
)

// The wait also bounds the database integrity check, which is slow on a busy runner.
const verifyWait = 2 * time.Second

func TestVerifyReleaseTellsMissingAgentsFromAnUnhealthyRelease(t *testing.T) {
	ctx := context.Background()
	live := filepath.Join(t.TempDir(), storeFilename)
	db, err := store.Open(ctx, live)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	want := selfupgrade.VerifyExpect{AgentsOnline: 2}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener := func(ctx context.Context) error { return dialAgentListener(ctx, ln.Addr().String()) }
	healthy := func(context.Context, time.Duration) error { return nil }
	detail, err := verifyReleaseWith(ctx, healthy, listener, live, verifyWait, want)
	if !errors.Is(err, selfupgrade.ErrAgentsMissing) || !strings.Contains(detail, "readyz ok") {
		t.Fatalf("detail = %q err = %v, want ErrAgentsMissing with what passed", detail, err)
	}
	down := errors.New("readyz 503")
	_, err = verifyReleaseWith(ctx, func(context.Context, time.Duration) error { return down }, listener, live, verifyWait, want)
	if !errors.Is(err, down) || errors.Is(err, selfupgrade.ErrAgentsMissing) {
		t.Fatalf("err = %v, want the health failure", err)
	}
	want = selfupgrade.VerifyExpect{Schema: 1, AgentsOnline: 2}
	if _, err = verifyReleaseWith(ctx, healthy, listener, live, verifyWait, want); err == nil || errors.Is(err, selfupgrade.ErrAgentsMissing) {
		t.Fatalf("err = %v, want a schema failure that is not a warning", err)
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	want = selfupgrade.VerifyExpect{AgentsOnline: 2}
	if _, err = verifyReleaseWith(ctx, healthy, listener, live, verifyWait, want); err == nil || errors.Is(err, selfupgrade.ErrAgentsMissing) {
		t.Fatalf("err = %v, want a failure that rolls back when nothing listens for agents", err)
	}
	// One agent that did come back proves the listener works.
	db, err = store.Open(ctx, live)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO nodes (id, name, status) VALUES ('n1', 'n1', 'online')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = verifyReleaseWith(ctx, healthy, listener, live, verifyWait, want); !errors.Is(err, selfupgrade.ErrAgentsMissing) {
		t.Fatalf("err = %v, want only a warning", err)
	}
}

func TestMigrateCheckSeparatesARefusalFromNoAnswer(t *testing.T) {
	dir := t.TempDir()
	snapshot := filepath.Join(dir, "snap.db")
	if err := os.WriteFile(snapshot, []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		script       string
		inconclusive bool
	}{
		"migration fails": {"echo broken >&2; exit 1", false},
		"killed":          {"kill -9 $$", true},
		"no result":       {"echo hello", true},
	} {
		t.Run(name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "release")
			body := "#!/bin/sh\n# " + migrateCheckMarker + "\n" + tt.script + "\n"
			if err := os.WriteFile(bin, []byte(body), 0o700); err != nil { //nolint:gosec // a test script must be executable
				t.Fatal(err)
			}
			_, err := migrateCheckWith(context.Background(), bin, snapshot, dir)
			if err == nil || errors.Is(err, selfupgrade.ErrCheckInconclusive) != tt.inconclusive {
				t.Fatalf("err = %v, want inconclusive = %v", err, tt.inconclusive)
			}
		})
	}
}

func TestRestorePointHoldsTheKeys(t *testing.T) {
	for _, k := range []string{envMasterKeyFile, "APP_MASTER_KEY", selfupgrade.EnvMasterKeyInEnv} {
		t.Setenv(k, "")
	}
	outside := filepath.Join(t.TempDir(), "real")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		env    map[string]string
		master func(t *testing.T, path string)
		want   string
		err    error
	}{
		"plain file": {nil, func(t *testing.T, p string) { writeTestFile(t, p, "inside") }, "inside", nil},
		"link": {nil, func(t *testing.T, p string) {
			if err := os.Symlink(outside, p); err != nil {
				t.Fatal(err)
			}
		}, "outside", nil},
		"file named by the setting": {map[string]string{envMasterKeyFile: outside}, func(t *testing.T, p string) { writeTestFile(t, p, "stale") }, "outside", nil},
		"no key":                    {nil, func(*testing.T, string) {}, "", selfupgrade.ErrNoMasterKeyCopy},
		"key in the environment":    {map[string]string{selfupgrade.EnvMasterKeyInEnv: "1"}, func(*testing.T, string) {}, "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			dir := t.TempDir()
			tt.master(t, filepath.Join(dir, masterKeyFilename))
			want := map[string]string{meshKeyFilename: "mesh", agentCAKeyFilename: "ca", masterKeyFilename: tt.want}
			writeTestFile(t, filepath.Join(dir, meshKeyFilename), "mesh")
			writeTestFile(t, filepath.Join(dir, agentCAKeyFilename), "ca")
			snap := filepath.Join(dir, "snap.db")
			writeTestFile(t, snap, "db")
			deps := selfupgrade.Deps{BinaryPath: snap}
			wireSafetyNet(&deps, "levelrail-test", dir, filepath.Join(dir, storeFilename), "", slog.New(slog.DiscardHandler))
			id, err := deps.RestorePoint(context.Background(), selfupgrade.Attempt{ID: "su-1", SnapshotAt: time.Now()}, snap)
			if !errors.Is(err, tt.err) || id == "" {
				t.Fatalf("id = %q err = %v, want %v", id, err, tt.err)
			}
			for file, body := range want {
				raw, _ := os.ReadFile(filepath.Join(dir, selfupgrade.RestorePointDir, id, "keys", file)) //nolint:gosec // test temp dir
				if string(raw) != body {
					t.Errorf("%s copy = %q, want %q", file, raw, body)
				}
			}
		})
	}
}

func writeTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The restore that puts the database back uses the same edits as the test restore. When they always
// fail, a release that migrated the data and is not healthy must still give way to the old one.
func TestRollbackWorksWhenRestoreEditsAlwaysFail(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	live, exe := filepath.Join(dir, storeFilename), filepath.Join(dir, "levelrail")
	db, err := store.Open(ctx, live)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO pending_teardowns (name, created_at) VALUES ('a', '2020-01-01T00:00:00Z')`,
		`CREATE TRIGGER no_edits BEFORE DELETE ON pending_teardowns BEGIN SELECT RAISE(ABORT, 'no edits'); END`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	newest, err := store.MaxSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, exe, "OLD")
	logger := slog.New(slog.DiscardHandler)
	d := selfUpgradeDeps(selfUpgradeFlags{}, exe, "levelrail-test", dir, live, "", selfupgrade.NewJournal(dir), logger)
	running := func() string {
		raw, _ := os.ReadFile(exe) //nolint:gosec // test temp dir
		return string(raw)
	}
	d.WorkDir, d.Asset = filepath.Join(dir, "work"), "asset"
	d.Fetch = func(_ context.Context, _, asset, work string) (selfupgrade.Fetched, error) {
		if err := os.MkdirAll(work, 0o700); err != nil {
			return selfupgrade.Fetched{}, err
		}
		f := selfupgrade.Fetched{BinaryPath: filepath.Join(work, asset), ChecksumsPath: filepath.Join(work, "sums")}
		writeTestFile(t, f.BinaryPath, "NEW")
		_, sum, err := store.FileSHA256(f.BinaryPath)
		writeTestFile(t, f.ChecksumsPath, sum+"  "+asset+"\n")
		return f, err
	}
	d.VerifySig = func(context.Context, string, string) (string, error) { return "ok", nil }
	d.Probe = func(context.Context, string) (selfupgrade.ProbeInfo, error) {
		return selfupgrade.ProbeInfo{Version: "v1.1.0", Schema: newest + 1}, nil
	}
	d.MigrateTest = func(context.Context, string, string) (int, error) { return newest + 1, nil }
	d.Stop = func(context.Context) error { return nil }
	d.Start = func(ctx context.Context) error {
		if running() != "NEW" {
			return nil
		}
		raw, err := sql.Open("sqlite", "file:"+live)
		if err != nil {
			return err
		}
		defer func() { _ = raw.Close() }()
		_, err = raw.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, 'x', '')`, newest+1)
		return err
	}
	d.WaitHealthy = func(ctx context.Context, _ time.Duration) error {
		schema, err := d.DBSchema(ctx)
		if err == nil && (running() == "NEW" || schema != newest) {
			err = errors.New("not healthy")
		}
		return err
	}
	a, err := selfupgrade.Apply(ctx, d, selfupgrade.Request{ID: "su-1", CurrentVersion: "v1.0.0", TargetVersion: "v1.1.0"})
	if a.Outcome != selfupgrade.OutcomeRolledBack || !a.DatabaseRestored || running() != "OLD" {
		t.Fatalf("outcome = %s restored = %v running = %s err = %v", a.Outcome, a.DatabaseRestored, running(), err)
	}
	if kept, _ := filepath.Glob(live + ".before-rollback-*"); len(kept) == 0 {
		t.Fatal("the failed run's database was not kept")
	}
	if _, err := os.Stat(filepath.Join(dir, orphans.HoldFilename)); err != nil {
		t.Fatalf("restored without the after restore marker: %v", err)
	}
	warned := false
	for _, s := range a.Steps {
		for _, w := range s.Warnings {
			warned = warned || w.Check == selfupgrade.CheckRestore
		}
	}
	if !warned {
		t.Fatal("the failed test restore is not recorded, so this test proves nothing")
	}
}
