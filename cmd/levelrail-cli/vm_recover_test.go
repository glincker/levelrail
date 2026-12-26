package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime"
)

const vmRecoverBackup = vmGuestRoot + "/" + vmBackupPrefix + "20260101T000000Z"

func unfinishedVM(t *testing.T) (*vmEnv, *fakeLima) {
	t.Helper()
	e, f := runningVM(t)
	rec := &vmruntime.UpgradeBackup{Path: vmRecoverBackup, Result: vmUpgradeRollbackFailed}
	if err := e.recordUpgrade(rec); err != nil {
		t.Fatal(err)
	}
	return e, f
}

func recordedResult(t *testing.T, e *vmEnv) string {
	t.Helper()
	s, err := e.load()
	if err != nil || s.UpgradeBackup == nil {
		t.Fatalf("no record: %v", err)
	}
	return s.UpgradeBackup.Result
}

func TestVMRecoverShowsChoicesAndChangesNothing(t *testing.T) {
	for _, args := range [][]string{{"recover"}, {"recover", "--restore"}} {
		e, f := unfinishedVM(t)
		_, out, _ := runVMCmd(e, nil, args...)
		if !strings.Contains(out, vmRecoverBackup) || f.did("shell levelrail -- sudo") || recordedResult(t, e) != vmUpgradeRollbackFailed {
			t.Fatalf("%v: %q %v", args, out, f.calls)
		}
	}
}

func TestVMRecoverRestore(t *testing.T) {
	e, f := unfinishedVM(t)
	code, _, errs := runVMCmd(e, nil, "recover", "--restore", "--yes")
	if code != exitOK || recordedResult(t, e) != vmUpgradeRolledBack {
		t.Fatalf("%d %q %v", code, errs, f.calls)
	}
	if calls := strings.Join(f.calls, "\n"); strings.Contains(calls, "rm -rf "+vmRecoverBackup) {
		t.Fatalf("backup deleted: %v", f.calls)
	}
}

func TestVMRecoverRestoreNeedsBackupData(t *testing.T) {
	e, f := unfinishedVM(t)
	e.runner = failingLima{f, "test -d " + vmRecoverBackup, errors.New("missing")}
	code, _, _ := runVMCmd(e, nil, "recover", "--restore", "--yes")
	if code == exitOK || f.did("shell levelrail -- sudo rm") || recordedResult(t, e) != vmUpgradeRollbackFailed {
		t.Fatalf("%d %v", code, f.calls)
	}
}

func TestVMRecoverIsolationFailureStopsVM(t *testing.T) {
	for flag, want := range map[string]string{"--restore": vmUpgradeRolledBack, "--keep": vmUpgradeRollbackFailed} {
		e, f := unfinishedVM(t)
		f.isoResult = "fail"
		code, _, errs := runVMCmd(e, nil, "recover", flag, "--yes")
		if code == exitOK || !f.did("stop --force") || recordedResult(t, e) != want {
			t.Fatalf("%s: %d %q %v", flag, code, errs, f.calls)
		}
	}
}

func TestVMRecoverKeep(t *testing.T) {
	e, f := unfinishedVM(t)
	code, _, errs := runVMCmd(e, nil, "recover", "--keep")
	if code != exitOK || recordedResult(t, e) != vmUpgradeOK {
		t.Fatalf("%d %q %v", code, errs, f.calls)
	}
}

func TestVMRecoverKeepRefusesAfterStartedRestore(t *testing.T) {
	e, _ := unfinishedVM(t)
	if err := e.recordUpgrade(&vmruntime.UpgradeBackup{Path: vmRecoverBackup, Result: vmUpgradeRollbackFailed, RestoreStarted: true}); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runVMCmd(e, nil, "recover", "--keep"); code == exitOK || !strings.Contains(errs, "restore was started") {
		t.Fatalf("%d %q", code, errs)
	}
	for _, suffix := range []string{vmRestoreSuffix, vmOldSuffix} {
		e, f := unfinishedVM(t)
		f.paths = map[string]string{vmGuestData + suffix: "yes"}
		if code, _, errs := runVMCmd(e, nil, "recover", "--keep"); code == exitOK || recordedResult(t, e) != vmUpgradeRollbackFailed {
			t.Fatalf("%s: %d %q", suffix, code, errs)
		}
	}
}

func TestVMRecoverRestoreFailedCopyTouchesNothing(t *testing.T) {
	e, f := unfinishedVM(t)
	e.runner = failingLima{f, "cp -a " + vmRecoverBackup, errors.New("disk full")}
	code, _, errs := runVMCmd(e, nil, "recover", "--restore", "--yes")
	s, err := e.load()
	if code == exitOK || err != nil || s.UpgradeBackup.RestoreStarted || strings.Contains(strings.Join(f.calls, "\n"), "systemctl stop") {
		t.Fatalf("%d %q %v", code, errs, f.calls)
	}
}

func TestVMRecoverRestoreAbortsWhenBinaryCheckFails(t *testing.T) {
	e, f := unfinishedVM(t)
	f.paths = map[string]string{vmRecoverBackup + "/levelrail.bin": ""}
	code, _, errs := runVMCmd(e, nil, "recover", "--restore", "--yes")
	if code == exitOK || !strings.Contains(errs, "could not check") || strings.Contains(strings.Join(f.calls, "\n"), "cp -a") {
		t.Fatalf("%d %q %v", code, errs, f.calls)
	}
}

func TestVMRecoverGuestStepTimeout(t *testing.T) {
	e, f := unfinishedVM(t)
	code, _, errs := runVMCmd(e, map[string]string{envVMGuestStepTimeout: "soon"}, "recover", "--restore", "--yes")
	if code == exitOK || !strings.Contains(errs, envVMGuestStepTimeout) || f.did("shell") {
		t.Fatalf("%d %q %v", code, errs, f.calls)
	}
}

func TestVMRecoverJSON(t *testing.T) {
	e, _ := unfinishedVM(t)
	for _, c := range []struct {
		args       []string
		unfinished bool
		result     string
	}{{[]string{"recover", "--json"}, true, vmUpgradeRollbackFailed}, {[]string{"recover", "--restore", "--yes", "--json"}, false, vmUpgradeRolledBack}} {
		code, out, errs := runVMCmd(e, nil, c.args...)
		var r vmRecoverReport
		if err := json.Unmarshal([]byte(out), &r); err != nil || code != exitOK {
			t.Fatalf("%d %q %q %v", code, out, errs, err)
		}
		if r.Unfinished != c.unfinished || r.Upgrade == nil || r.Upgrade.Result != c.result || (len(r.Choices) > 0) != c.unfinished {
			t.Fatalf("%v: %q", c.args, out)
		}
	}
}
