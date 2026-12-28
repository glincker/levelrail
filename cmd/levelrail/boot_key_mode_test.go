package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMasterKeyPathTightensDefaultKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	t.Setenv(envMasterKeyFile, "")
	dir := t.TempDir()
	key := filepath.Join(dir, masterKeyFilename)
	if err := os.WriteFile(key, []byte("k"), 0o644); err != nil { //nolint:gosec // the loose mode under test
		t.Fatal(err)
	}
	if _, err := masterKeyPath(dir); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(key)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v (%v), want 0600", st.Mode().Perm(), err)
	}
}

func TestMasterKeyPathSurvivesFailedChmod(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	t.Setenv(envMasterKeyFile, "")
	dir := t.TempDir()
	key := filepath.Join(dir, masterKeyFilename)
	if err := os.WriteFile(key, []byte("k"), 0o644); err != nil { //nolint:gosec // the loose mode under test
		t.Fatal(err)
	}
	prev := chmodKey
	chmodKey = func(string, os.FileMode) error { return os.ErrPermission }
	t.Cleanup(func() { chmodKey = prev })
	got, err := masterKeyPath(dir)
	if err != nil || got != key {
		t.Fatalf("masterKeyPath = %q, %v, want %q", got, err, key)
	}
}
