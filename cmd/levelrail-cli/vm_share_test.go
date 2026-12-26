package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime"
)

func TestVMShareAddListStartRemove(t *testing.T) {
	e, _ := testVM(t)
	if code, _, errs := runVMCmd(e, nil, "init", "--no-start"); code != exitOK {
		t.Fatal(errs)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "My Notes")
	other := filepath.Join(root, "other")
	for _, d := range []string{dir, other, filepath.Join(e.homeDir, ".ssh")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"/", e.homeDir, e.dataDir, filepath.Join(e.homeDir, ".ssh"), link, "relative", filepath.Join(root, "missing")} {
		if code, _, _ := runVMCmd(e, nil, "share", "add", bad); code == exitOK {
			t.Errorf("share add %s must fail", bad)
		}
	}
	if code, out, errs := runVMCmd(e, nil, "share", "add", dir+"/"); code != exitOK || !strings.Contains(out, "/mnt/shares/My-Notes") {
		t.Fatalf("add: %d %s %s", code, out, errs)
	}
	if code, _, _ := runVMCmd(e, nil, "set", "shares-max", "1"); code != exitOK {
		t.Fatal("set shares-max")
	}
	if code, _, errs := runVMCmd(e, nil, "share", "add", other, "--guest-path", "/mnt/shares/o"); code == exitOK || !strings.Contains(errs, "limit of 1") {
		t.Fatalf("max not enforced: %s", errs)
	}
	if code, _, errs := runVMCmd(e, nil, "start", "--control-plane-bin", "/bin/x"); code != exitOK {
		t.Fatal(errs)
	}
	yaml, err := os.ReadFile(filepath.Join(e.instanceDir(), "lima.yaml"))
	if err != nil || !strings.Contains(string(yaml), dir) || !strings.Contains(string(yaml), "writable: false") || strings.Contains(string(yaml), "writable: true") {
		t.Fatalf("lima.yaml: %v\n%s", err, yaml)
	}
	list := func() vmShareList {
		_, out, _ := runVMCmd(e, nil, "share", "list", "--json")
		var l vmShareList
		if err := json.Unmarshal([]byte(out), &l); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return l
	}
	if l := list(); len(l.Shares) != 1 || l.Shares[0].State != shareActive || !l.Shares[0].ReadOnly || l.Max != 1 {
		t.Fatalf("list: %+v", l)
	}
	if code, _, errs := runVMCmd(e, nil, "share", "rm", "/mnt/shares/My-Notes"); code != exitOK {
		t.Fatal(errs)
	}
	if l := list(); len(l.Shares) != 1 || l.Shares[0].State != shareRemoved {
		t.Fatalf("removed share must show as still mounted: %+v", l)
	}
	if _, out, _ := runVMCmd(e, nil, "status"); !strings.Contains(out, "still mounted until restart") || !strings.Contains(out, "shares (applies on next start)") {
		t.Fatalf("status: %s", out)
	}
	if code, _, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", os.Args[0]); code == exitOK || !strings.Contains(errs, "shared folders changed") {
		t.Fatalf("upgrade with pending shares: %s", errs)
	}
}

func TestVMShareRelativeAndHomePaths(t *testing.T) {
	e, _ := testVM(t)
	if code, _, errs := runVMCmd(e, nil, "init", "--no-start"); code != exitOK {
		t.Fatal(errs)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e.homeDir = filepath.Join(root, "home")
	src, notes := filepath.Join(root, "src"), filepath.Join(e.homeDir, "notes")
	for _, d := range []string{src, notes} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	for _, c := range []struct{ add, rm, host string }{
		{"./src/", "src", src},
		{"~/notes", "~/notes/", notes},
		{"src", "/mnt/shares/src", src},
	} {
		if code, out, errs := runVMCmd(e, nil, "share", "add", c.add); code != exitOK || !strings.Contains(out, "Sharing "+c.host+" ") {
			t.Fatalf("add %s: %d %s %s", c.add, code, out, errs)
		}
		if code, out, errs := runVMCmd(e, nil, "share", "rm", c.rm); code != exitOK || !strings.Contains(out, "share of "+c.host+".") {
			t.Fatalf("rm %s: %d %s %s", c.rm, code, out, errs)
		}
	}
	if code, _, _ := runVMCmd(e, nil, "share", "add", ""); code == exitOK {
		t.Error("an empty folder must not mean the current one")
	}
}

func TestVMShareRemovedDuringBootStaysRemoved(t *testing.T) {
	e, f := testVM(t)
	if code, _, errs := runVMCmd(e, nil, "init", "--no-start"); code != exitOK {
		t.Fatal(errs)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runVMCmd(e, nil, "share", "add", dir, "--guest-path", "/mnt/shares/work"); code != exitOK {
		t.Fatal(errs)
	}
	f.hook = func(line string) {
		if !strings.HasPrefix(line, "start ") {
			return
		}
		if code, _, errs := runVMCmd(e, nil, "share", "rm", "/mnt/shares/work"); code != exitOK {
			t.Errorf("rm during boot: %s", errs)
		}
	}
	if code, _, errs := runVMCmd(e, nil, "start", "--control-plane-bin", "/bin/x"); code != exitOK {
		t.Fatal(errs)
	}
	s, err := vmruntime.Load(e.settingsPath)
	if err != nil || len(s.Shares) != 0 {
		t.Fatalf("the removed share came back: %+v %v", s.Shares, err)
	}
	if s.Applied == nil || len(s.Applied.Shares) != 1 {
		t.Fatalf("applied must record what this boot mounted: %+v", s.Applied)
	}
}

func TestVMShareSwappedForSymlinkBlocksStart(t *testing.T) {
	e, f := testVM(t)
	if code, _, errs := runVMCmd(e, nil, "init", "--no-start"); code != exitOK {
		t.Fatal(errs)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, secret := filepath.Join(root, "work"), filepath.Join(e.homeDir, ".ssh")
	for _, d := range []string{dir, secret} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if code, _, errs := runVMCmd(e, nil, "share", "add", dir); code != exitOK {
		t.Fatal(errs)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, dir); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	if code, _, _ := runVMCmd(e, nil, "start"); code == exitOK || f.did("start") {
		t.Fatalf("start must fail before limactl start: %v", f.calls)
	}
	if code, _, errs := runVMCmd(e, nil, "share", "rm", dir); code != exitOK {
		t.Fatal(errs)
	}
	s, err := vmruntime.Load(e.settingsPath)
	if err != nil || len(s.Shares) != 0 {
		t.Fatalf("settings: %v %+v", err, s.Shares)
	}
}
