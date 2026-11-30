package cliupdate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecordServerVersion_DropsEscapes(t *testing.T) {
	dir := t.TempDir()
	for _, hostile := range []string{"v1.5.16\x1b]0;owned\x07", "v1\x1b[31m", "v1.0.0 extra", string(make([]byte, 200))} {
		RecordServerVersion(dir, "https://x.example", hostile)
		if got := ServerVersionFor(dir, "https://x.example"); got != "" {
			t.Fatalf("hostile version %q was saved as %q", hostile, got)
		}
	}
	RecordServerVersion(dir, "https://x.example", " v1.5.16 ")
	if got := ServerVersionFor(dir, "https://x.example"); got != "v1.5.16" {
		t.Fatalf("clean version lost: %q", got)
	}
	// A state file written by an older build with an escape in it is cleaned on read.
	st := hintState{ServerVersions: map[string]string{"https://y.example": "v9\x1b[2J"}}
	writeState(filepath.Join(dir, stateFile), st)
	if got := ServerVersionFor(dir, "https://y.example"); got != "" {
		t.Fatalf("poisoned state reached the caller: %q", got)
	}
}

func TestWriteState_NeverFollowsAFixedTempPath(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("do not touch"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, stateFile)
	if err := os.Symlink(victim, path+".tmp"); err != nil {
		t.Fatal(err)
	}
	writeState(path, hintState{ServerVersions: map[string]string{"u": "v1"}})
	b, _ := os.ReadFile(victim) //nolint:gosec // test temp path
	if string(b) != "do not touch" {
		t.Fatalf("write went through the planted link: %q", b)
	}
	if got := readState(path).ServerVersions["u"]; got != "v1" {
		t.Fatalf("state not written: %q", got)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != stateFile && e.Name() != stateFile+".tmp" {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}
