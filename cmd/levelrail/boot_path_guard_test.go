package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootPathRefusalBlocksStoreOpen(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APP_DATA_DIR", dir)
	oldFn, oldExit := bootPathRefusalFn, exitProcess
	t.Cleanup(func() { bootPathRefusalFn, exitProcess = oldFn, oldExit })
	bootPathRefusalFn = func(context.Context, string, *slog.Logger) string { return "refusing: test\n" }
	code := 0
	exitProcess = func(c int) { code = c }
	db, err := openStoreObserved(context.Background(), nil)
	if err == nil || db != nil {
		t.Fatalf("expected refusal, got db=%v err=%v", db, err)
	}
	if code != 79 {
		t.Errorf("exit code = %d, want 79", code)
	}
	if _, statErr := os.Stat(filepath.Join(dir, storeFilename)); statErr == nil {
		t.Error("store file was created despite refusal")
	}
}

func TestSelfUpgradeRestartPolicyDropIn(t *testing.T) {
	p := filepath.Join(t.TempDir(), "20-restart-policy.conf")
	refreshRestartPolicy(p)
	if _, err := os.Stat(p); err == nil {
		t.Fatal("missing drop-in must not be created")
	}
	if err := os.WriteFile(p, []byte("[Service]\nRestartPreventExitStatus=78\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	refreshRestartPolicy(p)
	b, _ := os.ReadFile(p) //nolint:gosec // test temp path
	if !strings.Contains(string(b), "RestartPreventExitStatus=78 79") {
		t.Errorf("drop-in not updated: %s", b)
	}
}
