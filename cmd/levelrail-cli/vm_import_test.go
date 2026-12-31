package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/restore"
)

func TestVMImportRefusesBeforeTouchingTheGuest(t *testing.T) {
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	if err := w.WriteHeader(&tar.Header{Name: "../escape", Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "a.tar")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	for name, args := range map[string][]string{
		"yes without a checksum": {"--yes", path},
		"wrong checksum":         {"--yes", "--sha256", strings.Repeat("0", 64), path},
		"hostile archive":        {"--yes", "--sha256", hex.EncodeToString(sum[:]), path},
	} {
		e, f := runningVM(t)
		var out, errb bytes.Buffer
		if code := e.importCommand(context.Background(), "cli", args, strings.NewReader(""), &out, &errb, vmEnvMap(nil)); code == 0 {
			t.Errorf("%s: accepted", name)
		}
		for _, c := range f.calls {
			if strings.HasPrefix(c, "copy ") || strings.Contains(c, "systemctl stop") {
				t.Errorf("%s: guest was touched: %s", name, c)
			}
		}
	}
}

func TestVMImportUnfinishedAndLeftovers(t *testing.T) {
	e, f := runningVM(t)
	stale := filepath.Join(e.dataDir, ".vm-import-old")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.removeStaleStaging(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale staging was kept")
	}

	var out, errb bytes.Buffer
	if handled, err := e.recoverImport(context.Background(), vmFlags{}, &out, vmEnvMap(nil)); handled || err != nil {
		t.Fatalf("nothing to recover: %v, %v", handled, err)
	}
	if err := restore.SaveState(e.dataDir, &restore.State{Step: restore.StepSwapping, Backup: vmGuestRoot + "/replaced-s"}); err != nil {
		t.Fatal(err)
	}
	calls := len(f.calls)
	if code := e.importCommand(context.Background(), "cli", []string{"a.tar"}, strings.NewReader(""), &out, &errb, vmEnvMap(nil)); code == 0 || !strings.Contains(errb.String(), "vm recover") {
		t.Fatalf("import over an unfinished one: %d %s", code, errb.String())
	}
	if handled, err := e.recoverImport(context.Background(), vmFlags{}, &out, vmEnvMap(nil)); !handled || err != nil {
		t.Fatalf("describe: %v, %v", handled, err)
	}
	if _, err := e.recoverImport(context.Background(), vmFlags{restore: true}, &out, vmEnvMap(nil)); err == nil {
		t.Fatal("--restore without --yes must fail")
	}
	for _, c := range f.calls[calls:] {
		if strings.HasPrefix(c, "shell ") || strings.HasPrefix(c, "copy ") {
			t.Fatalf("the guest was touched: %s", c)
		}
	}
}

func pendingImport(t *testing.T) (*vmEnv, *fakeLima) {
	t.Helper()
	e, f := runningVM(t)
	st := &restore.State{Step: restore.StepSwapping, Backup: vmGuestRoot + "/replaced-s", Targets: []restore.StateTarget{{Label: "data", Live: vmGuestData}}}
	if err := restore.SaveState(e.dataDir, st); err != nil {
		t.Fatal(err)
	}
	return e, f
}

func TestVMRecoverImportKeepsTheStartGuards(t *testing.T) {
	e, f := pendingImport(t)
	f.status = "Stopped"
	if err := e.updateSettings(func(s *vmruntime.Settings) { s.DockerSocket = true }); err != nil {
		t.Fatal(err)
	}
	e.startWatch = func() error { return errors.New("no fork") }
	var out bytes.Buffer
	if _, err := e.recoverImport(context.Background(), vmFlags{restore: true, yes: true}, &out, vmEnvMap(nil)); err == nil || f.did("start ") {
		t.Fatalf("booted unwatched: %v %v", err, f.calls)
	}
}

func TestVMRecoverImportClearsABrokenVM(t *testing.T) {
	e, f := pendingImport(t)
	f.status = vmStatusBroken
	e.processes = func(context.Context) (map[int]string, error) { return nil, nil }
	f.hook = func(line string) {
		if strings.HasPrefix(line, "stop --force") {
			f.status = "Stopped"
		}
	}
	var out bytes.Buffer
	_, _ = e.recoverImport(context.Background(), vmFlags{restore: true, yes: true}, &out, vmEnvMap(nil))
	if !f.did("stop --force") || !f.did("start ") {
		t.Fatalf("%v", f.calls)
	}
}

func TestVMRecoverImportJSONStillActs(t *testing.T) {
	e, f := pendingImport(t)
	var out bytes.Buffer
	if _, err := e.recoverImport(context.Background(), vmFlags{jsonOut: true, restore: true, yes: true}, &out, vmEnvMap(nil)); err != nil {
		t.Fatal(err, f.calls)
	}
	if pending, _ := e.importPending(); pending || !strings.Contains(out.String(), `"unfinished"`) {
		t.Fatalf("%v %q %v", pending, out.String(), f.calls)
	}
}

func TestVMRestartLeavesTheVMUpDuringAnImport(t *testing.T) {
	e, f := pendingImport(t)
	if code, _, errs := runVMCmd(e, nil, "restart"); code == exitOK || f.did("stop") || !strings.Contains(errs, "vm recover") {
		t.Fatalf("%d %q %v", code, errs, f.calls)
	}
}

func TestVMRecoverImportWatchesWhatWasApplied(t *testing.T) {
	e, f := pendingImport(t)
	f.status = "Stopped"
	if err := e.updateSettings(func(s *vmruntime.Settings) {
		s.DockerSocket, s.Applied = false, &vmruntime.Applied{DockerSocket: true}
	}); err != nil {
		t.Fatal(err)
	}
	watched, marked := false, false
	e.startWatch = func() error { watched = true; return nil }
	f.hook = func(line string) {
		if strings.HasPrefix(line, "start ") {
			s, err := e.load()
			marked = err == nil && e.starting(s)
		}
	}
	var out bytes.Buffer
	release := holdLifecycle(t, e)
	defer release()
	_, _ = e.recoverImport(context.Background(), vmFlags{restore: true, yes: true}, &out, vmEnvMap(nil))
	if !watched || !marked {
		t.Fatalf("watched %t, marked as starting %t: %v", watched, marked, f.calls)
	}
}
