package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
)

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
	healthy := func(context.Context, time.Duration) error { return nil }
	detail, err := verifyReleaseWith(ctx, healthy, live, 200*time.Millisecond, want)
	if !errors.Is(err, selfupgrade.ErrAgentsMissing) || !strings.Contains(detail, "readyz ok") {
		t.Fatalf("detail = %q err = %v, want ErrAgentsMissing with what passed", detail, err)
	}
	down := errors.New("readyz 503")
	_, err = verifyReleaseWith(ctx, func(context.Context, time.Duration) error { return down }, live, 200*time.Millisecond, want)
	if !errors.Is(err, down) || errors.Is(err, selfupgrade.ErrAgentsMissing) {
		t.Fatalf("err = %v, want the health failure", err)
	}
	want = selfupgrade.VerifyExpect{Schema: 1, AgentsOnline: 2}
	if _, err = verifyReleaseWith(ctx, healthy, live, 200*time.Millisecond, want); err == nil || errors.Is(err, selfupgrade.ErrAgentsMissing) {
		t.Fatalf("err = %v, want a schema failure that is not a warning", err)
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
	dir := t.TempDir()
	write := func(name string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write(masterKeyFilename)
	write(meshKeyFilename)
	deps := selfupgrade.Deps{BinaryPath: write("levelrail")}
	wireSafetyNet(&deps, "levelrail", dir, filepath.Join(dir, storeFilename), "", nil)
	id, err := deps.RestorePoint(context.Background(), selfupgrade.Attempt{ID: "su-1", SnapshotAt: time.Now()}, write("snap.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{masterKeyFilename, meshKeyFilename} {
		raw, err := os.ReadFile(filepath.Join(dir, selfupgrade.RestorePointDir, id, "keys", name)) //nolint:gosec // test temp dir
		if err != nil || string(raw) != name {
			t.Errorf("%s copy = %q, %v", name, raw, err)
		}
	}
}
