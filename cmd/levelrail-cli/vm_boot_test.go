package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
)

// steppingClock gives the env a fake time that each poll advances by a minute.
func steppingClock(e *vmEnv) {
	t := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	e.now = func() time.Time { return t }
	e.sleep = func(time.Duration) { t = t.Add(time.Minute) }
}

func TestBootClockExtendsOnlyWithProgressUpToTheMaximum(t *testing.T) {
	e, _ := testVM(t)
	steppingClock(e)
	c := e.newClock(vmruntime.BootWindow{Base: 20 * time.Minute, Max: 30 * time.Minute, Stall: 5 * time.Minute})
	var elapsed int
	for ; !c.expired(); elapsed++ {
		c.observe(strings.Repeat("x", elapsed+1))
		e.sleep(0)
	}
	if elapsed < 30 || elapsed > 31 {
		t.Fatalf("a guest that keeps progressing ended after %d minutes", elapsed)
	}
	steppingClock(e)
	c = e.newClock(vmruntime.BootWindow{Base: 20 * time.Minute, Max: 45 * time.Minute, Stall: 5 * time.Minute})
	c.observe("once")
	for elapsed = 0; !c.expired(); elapsed++ {
		e.sleep(0)
	}
	if elapsed != 21 {
		t.Fatalf("a stalled guest ended after %d minutes", elapsed)
	}
}

func TestVMFailedFirstBootIsResumedWithTheSavedControlPlane(t *testing.T) {
	e, f := testVM(t)
	steppingClock(e)
	bin := fakeBin(t)
	f.failStart = true
	code, _, errs := runVMCmd(e, nil, "init", "--control-plane-bin", bin)
	if code == 0 || !strings.Contains(errs, "Setup is unfinished") || !f.did("stop --force levelrail") {
		t.Fatalf("code=%d err=%s calls=%v", code, errs, f.calls)
	}
	s, err := vmruntime.Load(e.settingsPath)
	if err != nil || s.Setup == nil || s.Setup.Failures != 1 || s.Setup.ControlPlaneBin != bin {
		t.Fatalf("setup %+v err %v", s.Setup, err)
	}
	f.failStart, f.calls = false, nil
	if code, _, errs = runVMCmd(e, nil, "start"); code != 0 {
		t.Fatalf("resume code=%d err=%s", code, errs)
	}
	if !f.did("copy "+bin) || !f.did("start --tty=false --timeout=46m0s levelrail") {
		t.Fatalf("calls %v", f.calls)
	}
	if s, _ = vmruntime.Load(e.settingsPath); s.Setup != nil || s.SetupIncomplete() {
		t.Fatalf("setup not cleared: %+v", s.Setup)
	}
	code, _, errs = runVMCmd(e, nil, "recreate", "--yes")
	if code == 0 || !strings.Contains(errs, "finished setup") || f.did("delete") {
		t.Fatalf("a finished VM must not be recreated: code=%d err=%s", code, errs)
	}
}

func TestVMSetupWithoutIsolationResultIsStoppedThenAdvisedToRecreate(t *testing.T) {
	e, f := testVM(t)
	steppingClock(e)
	f.bootID = "an-earlier-boot"
	env := map[string]string{vmruntime.EnvSetupAttempts: "2"}
	bin := fakeBin(t)
	code, _, errs := runVMCmd(e, env, "init", "--control-plane-bin", bin)
	if code == 0 || !strings.Contains(errs, "did not appear in time") || !strings.Contains(errs, "limit 20m0s") || f.status != "Stopped" {
		t.Fatalf("code=%d err=%s status=%s", code, errs, f.status)
	}
	if _, _, errs = runVMCmd(e, env, "start"); !strings.Contains(errs, "recreate it with") || f.status != "Stopped" {
		t.Fatalf("err=%s status=%s", errs, f.status)
	}
	_, out, _ := runVMCmd(e, env, "status", "--json")
	if !strings.Contains(out, `"recreate_advised": true`) {
		t.Fatalf("status %s", out)
	}
	f.calls = nil
	if code, _, _ = runVMCmd(e, env, "recreate"); code != exitUsage || f.did("delete") {
		t.Fatalf("recreate without confirmation: code=%d calls=%v", code, f.calls)
	}
	f.bootID = ""
	if code, _, errs = runVMCmd(e, env, "recreate", "--yes"); code != 0 || !f.did("delete --force levelrail") || !f.did("copy "+bin) {
		t.Fatalf("code=%d err=%s calls=%v", code, errs, f.calls)
	}
}

func TestVMRecreateKeepsTheVMWhenTheSavedControlPlaneChanged(t *testing.T) {
	e, f := testVM(t)
	bin := fakeBin(t)
	if code, _, errs := runVMCmd(e, nil, "init", "--no-start", "--control-plane-bin", bin); code != 0 {
		t.Fatal(errs)
	}
	if err := os.WriteFile(bin, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runVMCmd(e, nil, "recreate", "--yes"); code == 0 || !strings.Contains(errs, "Nothing was deleted") || f.did("delete") {
		t.Fatalf("code=%d err=%s", code, errs)
	}
}

func TestProductFamilyKeepsOnlyKnownNames(t *testing.T) {
	for in, want := range map[string]string{
		`    "product-name" = <"MacBook Pro (16-inch, Nov 2024)">`: "MacBook Pro",
		`"product-name" = <"Mac mini (2024)">`:                     "Mac mini",
		`"product-name" = <"Someone's Computer">`:                  "",
		`"serial" = <"ABC">`:                                       "",
	} {
		if got := productFamily(in); got != want {
			t.Errorf("%s: %q want %q", in, got, want)
		}
	}
}
