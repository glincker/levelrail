package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime"
)

func runVMConfig(e *vmEnv, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := e.config(context.Background(), "cli", args, strings.NewReader(""), &out, &errb, vmEnvMap(nil))
	return code, out.String(), errb.String()
}

func teamFile(t *testing.T, body string) (path, sum string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "team.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte(body))
	return path, hex.EncodeToString(h[:])
}

func TestVMConfigApplyNeedsChecksumAndShowsChanges(t *testing.T) {
	e, _, _ := networkVM(t)
	dns(e, "10.0.0.5")
	path, sum := teamFile(t, `{"version":1,"private_hosts":["git.corp:443"],"memory_mib":4096}`)
	for name, args := range map[string][]string{
		"no terminal, no yes": {"apply", path},
		"no checksum":         {"apply", "--yes", path},
		"wrong checksum":      {"apply", "--yes", "--sha256", strings.Repeat("0", 64), path},
	} {
		if code, _, _ := runVMConfig(e, args...); code == 0 {
			t.Errorf("%s was applied", name)
		}
	}
	if s, _ := e.load(); len(s.PrivateHosts) != 0 || s.MemoryMiB != 3072 {
		t.Fatalf("a refused apply changed settings: %+v", s)
	}
	code, out, errs := runVMConfig(e, "apply", "--yes", "--sha256", sum, path)
	if code != 0 || !strings.Contains(out, "allow private host git.corp:443") || !strings.Contains(out, "memory: 3072 -> 4096") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if s, _ := e.load(); len(s.PrivateHosts) != 1 || s.MemoryMiB != 4096 {
		t.Fatalf("settings %+v", s)
	}
}

func TestVMConfigRefusesHostileFileAndMissingVM(t *testing.T) {
	e, _, _ := networkVM(t)
	dns(e, "127.0.0.1")
	for name, body := range map[string]string{
		"loopback answer": `{"version":1,"private_hosts":["git.corp:443"]}`,
		"unknown field":   `{"version":1,"shares":["/"]}`,
	} {
		path, sum := teamFile(t, body)
		if code, _, _ := runVMConfig(e, "apply", "--yes", "--sha256", sum, path); code == 0 {
			t.Errorf("%s was applied", name)
		}
	}
	if err := os.Remove(e.settingsPath); err != nil {
		t.Fatal(err)
	}
	path, sum := teamFile(t, `{"version":1,"memory_mib":4096}`)
	if code, _, errs := runVMConfig(e, "apply", "--yes", "--sha256", sum, path); code == 0 || !strings.Contains(errs, "vm init") {
		t.Fatalf("%d %s", code, errs)
	}
}

func TestVMConfigExportRoundTrip(t *testing.T) {
	e, _, _ := networkVM(t)
	if err := vmruntime.Update(e.settingsPath, func(s *vmruntime.Settings) error {
		s.NoProxy = []string{".corp"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "team.json")
	if code, _, errs := runVMConfig(e, "export", path); code != 0 {
		t.Fatal(errs)
	}
	if code, _, _ := runVMConfig(e, "export", path); code == 0 {
		t.Fatal("an existing file was overwritten")
	}
	raw, err := os.ReadFile(path) //nolint:gosec // test file
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(raw)
	if code, out, errs := runVMConfig(e, "apply", "--yes", "--sha256", hex.EncodeToString(h[:]), path); code != 0 || !strings.Contains(out, "Nothing to change") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
}
