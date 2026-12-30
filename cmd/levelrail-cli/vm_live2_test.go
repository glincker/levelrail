package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime/restore"
)

func TestVMImportTakesFlagsBeforeTheFile(t *testing.T) {
	var out, errb bytes.Buffer
	runVM("cli", []string{"import", "--yes", "--sha256", "x", "--identity", "k", "a.tar"}, &out, &errb, vmEnvMap(map[string]string{"APP_VM_ENABLED": "off"}))
	if strings.Contains(errb.String(), "not defined") || !strings.Contains(errb.String(), "APP_VM_ENABLED") {
		t.Fatalf("%q", errb.String())
	}
}

func TestVMStatusAndRecoverAfterAKilledImport(t *testing.T) {
	e, _ := pendingImport(t)
	if err := restore.SaveState(e.dataDir, &restore.State{Step: restore.StepHolding, Backup: vmGuestRoot + "/replaced-s"}); err != nil {
		t.Fatal(err)
	}
	if _, out, errs := runVMCmd(e, nil, "status"); !strings.Contains(out, "Import:     UNFINISHED") || !strings.Contains(out, "vm recover") {
		t.Fatalf("%q %q", out, errs)
	}
	stale := filepath.Join(e.dataDir, ".vm-import-killed")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runVMCmd(e, nil, "recover")
	if code != exitOK || strings.Contains(out, "--keep") {
		t.Fatalf("%d %q %q", code, out, errs)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("the unpacked archive was left behind")
	}
}

func TestVMRecoverWaitsForTheAPI(t *testing.T) {
	e, _ := pendingImport(t)
	asked := 0
	e.probe = func(context.Context, int) error {
		asked++
		return nil
	}
	var out bytes.Buffer
	if _, err := e.recoverImport(context.Background(), vmFlags{restore: true, yes: true}, &out, vmEnvMap(nil)); err != nil || asked == 0 {
		t.Fatalf("%v, asked %d", err, asked)
	}
}

func TestVMExportRefusesAnotherKeyTypeShortly(t *testing.T) {
	e, _ := runningVM(t)
	key := "age1pq" + strings.Repeat("q", 2000)
	_, _, errs := runVMCmd(e, nil, "export", "--encrypt", key, filepath.Join(t.TempDir(), "a.tar"))
	if !strings.Contains(errs, "X25519") || len(errs) > 300 {
		t.Fatalf("%q", errs)
	}
}
