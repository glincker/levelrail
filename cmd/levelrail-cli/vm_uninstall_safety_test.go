package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/buildernode"
)

func TestVMUninstallRefusesAnInstanceItDidNotMake(t *testing.T) {
	for _, other := range []string{buildernode.Instance, "mine"} {
		t.Run(other, func(t *testing.T) {
			e, f := runningVM(t)
			dir := filepath.Join(e.limaDir(), other)
			for _, d := range []string{dir, e.instanceDir(), filepath.Join(e.limaDir(), "_config")} {
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			code, _, errs := runVMCmd(e, nil, "uninstall", "--yes")
			if code == exitOK || !strings.Contains(errs, other) || !strings.Contains(errs, "nothing was deleted") {
				t.Fatalf("%d %q", code, errs)
			}
			if _, err := os.Stat(dir); err != nil {
				t.Fatal("the other VM was deleted")
			}
			for _, c := range f.calls {
				if strings.HasPrefix(c, "stop") || strings.HasPrefix(c, "delete") {
					t.Fatalf("called %s", c)
				}
			}
		})
	}
}

func TestVMUninstallWithoutLima(t *testing.T) {
	e, _ := runningVM(t)
	e.runner = nil
	if err := os.MkdirAll(e.instanceDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	e.processes = func(context.Context) (map[int]string, error) {
		return map[int]string{42: "limactl hostagent " + e.instanceDir() + "/ha.sock"}, nil
	}
	var out bytes.Buffer
	if err := e.reset(context.Background(), true, false, &out); err == nil {
		t.Fatal("deleted under a running VM")
	}
	if _, err := os.Stat(e.instanceDir()); err != nil {
		t.Fatal(err)
	}
	e.processes = func(context.Context) (map[int]string, error) { return map[int]string{}, nil }
	if err := e.reset(context.Background(), true, false, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.instanceDir()); !os.IsNotExist(err) {
		t.Fatal("files were kept")
	}
}

func TestVMResetGoesOnPastAStuckPath(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	e, _ := runningVM(t)
	stuck := filepath.Join(e.dataDir, vmControlPlaneDir, "locked")
	if err := os.MkdirAll(stuck, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stuck, "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stuck, 0o500); err != nil { //nolint:gosec // test folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) }) //nolint:gosec // test folder
	var out bytes.Buffer
	err := e.reset(context.Background(), false, false, &out)
	if err == nil || !strings.Contains(err.Error(), vmControlPlaneDir) || strings.Contains(out.String(), "Done.") {
		t.Fatalf("%v %q", err, out.String())
	}
	if _, serr := os.Stat(e.settingsPath); !os.IsNotExist(serr) {
		t.Fatal("the other paths were not removed")
	}
}

func TestVMUninstallChecksTheLimaHomeAgain(t *testing.T) {
	e, f := runningVM(t)
	builder := filepath.Join(e.limaDir(), buildernode.Instance)
	f.hook = func(line string) {
		if strings.HasPrefix(line, "delete ") {
			_ = os.MkdirAll(builder, 0o700)
		}
	}
	var out bytes.Buffer
	if err := e.reset(context.Background(), true, false, &out); err == nil {
		t.Fatal("a VM made meanwhile must be reported")
	}
	if _, err := os.Stat(builder); err != nil {
		t.Fatal("the new build node was deleted")
	}
}

func TestVMDeleteOfABrokenVMKeepsOtherProcesses(t *testing.T) {
	e, f := runningVM(t)
	f.status = vmStatusBroken
	if err := os.MkdirAll(e.instanceDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	pid := filepath.Join(e.instanceDir(), "ha.pid")
	if err := os.WriteFile(pid, []byte("42"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.processes = func(context.Context) (map[int]string, error) { return map[int]string{42: "editor"}, nil }
	seen := false
	f.hook = func(line string) {
		if strings.HasPrefix(line, "delete ") {
			_, err := os.Stat(pid)
			seen = os.IsNotExist(err)
		}
	}
	var out bytes.Buffer
	if err := e.reset(context.Background(), false, false, &out); err != nil || !seen {
		t.Fatalf("stale pid file left for the delete: %v", err)
	}
}

func TestVMUninstallKeepsLimaDisks(t *testing.T) {
	e, _ := runningVM(t)
	if err := os.MkdirAll(filepath.Join(e.limaDir(), "_disks", "mine"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.refuseForeignInstances(); err == nil {
		t.Fatal("a user's disk would be deleted")
	}
}

func TestVMUninstallAdviceWithoutLima(t *testing.T) {
	e, _ := runningVM(t)
	e.runner = nil
	if err := os.MkdirAll(filepath.Join(e.limaDir(), buildernode.Instance), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.refuseForeignInstances(); err == nil || !strings.Contains(err.Error(), "vm lima install") {
		t.Fatalf("%v", err)
	}
}
