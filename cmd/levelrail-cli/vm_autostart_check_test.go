package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAutostartBroken(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "with space")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "a&b")
	plist := filepath.Join(dir, "x.plist")
	body := "<key>ProgramArguments</key><array><string>" + filepath.Join(dir, "a&amp;b") + "</string></array><key>PATH</key><string>" + dir + ":/usr/bin</string>"
	if err := os.WriteFile(plist, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := autostartBroken(plist); got != exe {
		t.Fatalf("missing program: %q", got)
	}
	if err := os.WriteFile(exe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := autostartBroken(plist); got != "" {
		t.Fatalf("present: %q", got)
	}
	for _, damaged := range []string{"", "<key>ProgramArguments</key><string>", "<key>Other</key>"} {
		if err := os.WriteFile(plist, []byte(damaged), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := autostartBroken(plist); got != "" {
			t.Errorf("%q: %q", damaged, got)
		}
	}
}

func TestAutostartOldLimaFolder(t *testing.T) {
	old := limaFound
	t.Cleanup(func() { limaFound = old })
	dir := t.TempDir()
	plist := filepath.Join(dir, "x.plist")
	if err := os.WriteFile(plist, []byte("<key>PATH</key><string>"+filepath.Join(dir, "gone")+":/usr/bin</string>"), 0o600); err != nil {
		t.Fatal(err)
	}
	for found, want := range map[bool]bool{true: false, false: true} {
		limaFound = func() bool { return found }
		if got := autostartBroken(plist) != ""; got != want {
			t.Errorf("lima found %t: broken %t", found, got)
		}
	}
}
