package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeAutostartHost(exe string) autostartHost {
	return autostartHost{
		executable: func() (string, error) { return exe, nil },
		lookPath:   func(string) (string, error) { return "/opt/tools/bin/limactl", nil },
	}
}

func fakeCLI(t *testing.T, rel ...string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(append([]string{dir}, rel...)...)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestVMAutostartOnStatusOffAndUninstall(t *testing.T) {
	e, _ := runningVM(t)
	exe := fakeCLI(t, "bin", "cli")
	var out bytes.Buffer
	if err := e.autostart("on", fakeAutostartHost(exe), &out); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(e.autostartPlist())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<string>" + exe + "</string><string>vm</string><string>start</string>", "RunAtLoad", "/opt/tools/bin:", "AbandonProcessGroup"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("missing %q in %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "KeepAlive") {
		t.Fatal("vm stop must stay stopped")
	}
	if _, status, _ := runVMCmd(e, nil, "status"); !strings.Contains(status, "Autostart:  on") {
		t.Fatalf("status %q", status)
	}
	if code, _, errs := runVMCmd(e, nil, "uninstall", "--yes"); code != exitOK || e.autostartOn() {
		t.Fatalf("%d %q", code, errs)
	}
	if code, off, _ := runVMCmd(e, nil, "autostart", "off"); code != exitOK || !strings.Contains(off, "was not on") {
		t.Fatalf("%d %q", code, off)
	}
}

func TestVMAutostartRefusesTemporaryAndResolvesBrew(t *testing.T) {
	exe := fakeCLI(t, "bin", "cli")
	host := fakeAutostartHost(exe)
	host.tempRoots = []string{filepath.Dir(filepath.Dir(exe))}
	if _, err := stableExecutable(host); err == nil {
		t.Fatal("temporary path accepted")
	}
	keg := fakeCLI(t, "Cellar", "cli", "1.0.0", "bin", "cli")
	prefix, _, _ := strings.Cut(keg, "/Cellar/")
	link := filepath.Join(prefix, "bin", "cli")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(keg, link); err != nil {
		t.Fatal(err)
	}
	if got, err := stableExecutable(fakeAutostartHost(keg)); err != nil || got != link {
		t.Fatalf("%q %v", got, err)
	}
}

func TestVMAutostartStartPrintsNoSetupLink(t *testing.T) {
	e, f := runningVM(t)
	f.setup = "secret-code"
	code, out, errs := runVMCmd(e, nil, "start")
	if code != exitOK || strings.Contains(out+errs, "secret-code") {
		t.Fatalf("%d %q %q", code, out, errs)
	}
}
