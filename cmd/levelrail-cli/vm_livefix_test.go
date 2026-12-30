package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/macosrt"
	"github.com/glincker/levelrail/internal/vmruntime/speedcheck"
)

func TestMissingSettingsOfAnExistingVM(t *testing.T) {
	e, _ := testVM(t)
	if _, err := e.load(); err == nil || !strings.Contains(err.Error(), "not initialised") {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.instanceDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.instanceDir(), "lima.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.load(); err == nil || !strings.Contains(err.Error(), "vm init --yes") {
		t.Fatal(err)
	}
}

func TestStatusDiskAndSpeedOutput(t *testing.T) {
	v := dfValues("Used Size Use%\n 3.1G 29G 11%\n")
	if v != "3.1G 29G 11%" || diskLine(v) != "3.1G of 29G used (11%)" || dfValues("") != "" {
		t.Errorf("%q %q", v, diskLine(v))
	}
	var w bytes.Buffer
	printSpeed(&w, []speedcheck.Result{{Kind: speedcheck.Write, Mac: time.Second, VM: time.Second}})
	lines := strings.Split(strings.TrimSpace(w.String()), "\n")
	if len(lines) != 2 || strings.Index(lines[0], "VM") != strings.LastIndex(lines[1], "1s") {
		t.Errorf("not a table: %q", w.String())
	}
}

func TestHelpHasNoEmptySectionAndFindsTheCommand(t *testing.T) {
	for _, args := range [][]string{{"--help", "start"}, {"share", "--help"}, {"egress", "--help"}, {"config", "--help"}} {
		var w bytes.Buffer
		if !printVMHelp("lr", args, &w) || strings.Contains(w.String(), "Setup:") {
			t.Errorf("%v: %s", args, w.String())
		}
		if args[1] == "--help" && strings.Contains(w.String(), "Usage of") {
			t.Errorf("%v has an empty flag section: %s", args, w.String())
		}
	}
}

func TestLimaMissingUsesTheTypedName(t *testing.T) {
	old := cliProg
	t.Cleanup(func() { cliProg = old })
	cliProg = "lrail"
	if got := errLimactlMissing.Error(); !strings.Contains(got, "lrail vm init") || strings.Contains(got, "levelrail-cli") {
		t.Error(got)
	}
}

func TestLeftoversAndFirstUpgrade(t *testing.T) {
	e, f := testVM(t)
	if err := os.MkdirAll(filepath.Join(e.homeDir, "Library", "Caches", "lima"), 0o700); err != nil {
		t.Fatal(err)
	}
	var w bytes.Buffer
	e.printLeftovers(&w)
	if !strings.Contains(w.String(), "rm -rf") || !strings.Contains(w.String(), "Caches") {
		t.Error(w.String())
	}
	e.startFirstUpgrade(context.Background())
	if !f.did("shell levelrail -- sudo systemd-run --no-block") {
		t.Error(f.calls)
	}
}

func TestHeartbeatSaysTheStep(t *testing.T) {
	var w bytes.Buffer
	stop := startHeartbeat(&w, time.Millisecond, func() string { return "docker" })
	time.Sleep(20 * time.Millisecond)
	stop()
	if !strings.Contains(w.String(), "at step docker") {
		t.Error(w.String())
	}
}

func TestDoctorDiskAdviceForAnExistingVM(t *testing.T) {
	got := macosrt.DiskCheck(macosrt.Deps{MinFreeGiB: 40, VMExists: true, FreeBytes: func(string) (int64, error) { return 13 << 30, nil }})
	if strings.Contains(got.Message, "create") || strings.Contains(got.Fix, "set disk") {
		t.Errorf("%+v", got)
	}
}
