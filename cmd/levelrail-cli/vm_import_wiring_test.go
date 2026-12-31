package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime/restore"
)

func TestVMCommandsPointAtAnUnfinishedImport(t *testing.T) {
	e, f := runningVM(t)
	if err := restore.SaveState(e.dataDir, &restore.State{Step: restore.StepSwapping, Backup: vmGuestRoot + "/replaced-s"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"start"}, {"export", filepath.Join(t.TempDir(), "a.tar")}, {"upgrade", "--control-plane-bin", "x"}} {
		if code, _, errs := runVMCmd(e, nil, args...); code == exitOK || !strings.Contains(errs, "vm recover") {
			t.Errorf("%v: %d %q", args, code, errs)
		}
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "stop ") || strings.Contains(c, "systemctl stop") {
			t.Errorf("the VM or server was stopped: %s", c)
		}
	}
	if _, out, errs := runVMCmd(e, nil, "status"); !strings.Contains(out, "vm recover") {
		t.Errorf("status: %q %q", out, errs)
	}
	if code, out, errs := runVMCmd(e, nil, "recover"); code != exitOK || !strings.Contains(out, "Unfinished import") {
		t.Errorf("recover: %d %q %q", code, out, errs)
	}
	found := false
	for _, p := range e.deletionPlan(false, false).paths {
		found = found || p == restore.StatePath(e.dataDir)
	}
	if !found {
		t.Error("reset would leave the import record")
	}
}

func TestVMCleanListsImportStaging(t *testing.T) {
	e, _ := runningVM(t)
	stale := filepath.Join(e.dataDir, ".vm-import-old")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := runVMCmd(e, nil, "clean"); code != exitOK || !strings.Contains(out, stale) {
		t.Fatalf("%d %q %q", code, out, errs)
	}
}

func TestGuidedImportQuestionReleasesThePager(t *testing.T) {
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	p := &lazyPager{dst: out, argv: []string{"cat"}, maxRows: 100}
	activePager = p
	t.Cleanup(func() { activePager = nil })
	g := &guidedRun{in: bufio.NewReader(strings.NewReader("n\n")), out: p}
	g.confirm("Attach the domain?")
	got, err := os.ReadFile(out.Name())
	if err != nil || !strings.Contains(string(got), "Attach the domain?") {
		t.Fatalf("question held back: %q %v", got, err)
	}
}
