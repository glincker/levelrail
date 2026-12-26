package main

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime"
)

func TestVMRestartStopsStartsAndAppliesPending(t *testing.T) {
	e, f := runningVM(t)
	if err := e.updateSettings(func(s *vmruntime.Settings) { s.MemoryMiB = 4096 }); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runVMCmd(e, nil, "restart")
	stop, start := slices.Index(f.calls, "stop levelrail"), slices.IndexFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "start ") })
	if code != exitOK || stop < 0 || start < stop || !strings.Contains(out, "Applied:    memory") {
		t.Fatalf("%d %q %q %v", code, out, errs, f.calls)
	}
}

func TestVMRestartDoesNotStartWhenStopFails(t *testing.T) {
	e, f := runningVM(t)
	e.runner = failingLima{f, "stop levelrail", errors.New("stuck")}
	code, _, errs := runVMCmd(e, nil, "restart")
	if code == exitOK || f.did("start ") || !strings.Contains(errs, "was not started") {
		t.Fatalf("%d %q %v", code, errs, f.calls)
	}
}

func TestVMRestartRefusesBeforeStopping(t *testing.T) {
	e, f := runningVM(t)
	if code, _, _ := runVMCmd(e, nil, "restart", "--control-plane-bin", t.TempDir()+"/none"); code == exitOK || f.did("stop") {
		t.Fatalf("bad binary: %d %v", code, f.calls)
	}
	release, err := e.beginOperation("export")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if code, _, _ := runVMCmd(e, nil, "restart"); code == exitOK || f.did("stop") {
		t.Fatalf("busy: %d %v", code, f.calls)
	}
}

func TestVMStartRestartRefuseDowngrade(t *testing.T) {
	for _, sub := range []string{"start", "restart"} {
		e, f := runningVM(t)
		f.version, f.binVersion = "v10.0.0", "v9.0.0"
		bin := fakeBin(t)
		code, _, errs := runVMCmd(e, nil, sub, "--control-plane-bin", bin)
		if code == exitOK || !strings.Contains(errs, "--allow-downgrade") || f.did("shell levelrail -- sudo install -m 0755 /tmp/levelrail-cp ") {
			t.Fatalf("%s: %d %q %v", sub, code, errs, f.calls)
		}
		if f.status != "Running" {
			t.Fatalf("%s: a refused binary must not leave the server down: %q", sub, f.status)
		}
		if code, _, errs := runVMCmd(e, nil, sub, "--control-plane-bin", bin, "--allow-downgrade"); code != exitOK || !f.did("copy "+bin) {
			t.Fatalf("%s: %d %q %v", sub, code, errs, f.calls)
		}
	}
}
