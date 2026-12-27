package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/selfupgrade"
)

func TestRestoreUnitKeepsLiveCopyAndCanUndo(t *testing.T) {
	boom := errors.New("boom")
	reload := daemonReload
	t.Cleanup(func() { daemonReload = reload })
	daemonReload = func(context.Context) error { return boom }

	dir := t.TempDir()
	saved, live := filepath.Join(dir, "saved.service"), filepath.Join(dir, "live.service")
	for path, body := range map[string]string{saved: "old", live: "new"} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		got, err := os.ReadFile(live) //nolint:gosec // test temp path
		if err != nil || string(got) != want {
			t.Fatalf("live unit %q %v, want %q", got, err, want)
		}
	}
	if err := restoreUnit(context.Background(), saved, live); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	check("old")
	if err := restoreUnit(context.Background(), saved+selfupgrade.UnitBackupSuffix, live); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	check("new")
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) > 0 {
		t.Fatalf("temp files left behind: %v", left)
	}
}
