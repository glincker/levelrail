//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime/guest"
)

// cancellingLima fails calls made on a cancelled context, as a real limactl process would.
type cancellingLima struct{ *fakeLima }

func (c cancellingLima) Run(ctx context.Context, args ...string) ([]byte, error) {
	out, err := c.fakeLima.Run(ctx, args...)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, err
}

// interruptOn sends this process one SIGINT at the first call that matches.
func interruptOn(t *testing.T, e *vmEnv, f *fakeLima, match func(line string) bool) {
	t.Helper()
	got := make(chan os.Signal, 1)
	signal.Notify(got, os.Interrupt)
	t.Cleanup(func() { signal.Stop(got) })
	sent := false
	f.hook = func(line string) {
		if sent || !match(line) {
			return
		}
		sent = true
		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		<-got
		// Lets the other listener cancel its context before the call returns.
		time.Sleep(50 * time.Millisecond)
	}
	e.runner = cancellingLima{f}
}

func TestVMInterruptExportRestartsControlPlane(t *testing.T) {
	for name, at := range map[string]string{"during stop": "systemctl stop", "during tar": "tar -C"} {
		t.Run(name, func(t *testing.T) {
			e, f := runningVM(t)
			interruptOn(t, e, f, func(l string) bool { return strings.Contains(l, at) })
			dir := t.TempDir()
			code, out, errs := runVMCmd(e, nil, "export", filepath.Join(dir, "b.tar"))
			if code == exitOK || !strings.Contains(errs, "interrupted;") || !strings.Contains(out, "restarting the control plane") {
				t.Fatalf("%d %q %q", code, out, errs)
			}
			if !strings.Contains(strings.Join(f.calls, "\n"), "systemctl start "+vmGuestUnit) {
				t.Errorf("control plane not restarted: %v", f.calls)
			}
			if left, _ := os.ReadDir(dir); len(left) != 0 {
				t.Errorf("files left behind: %v", left)
			}
		})
	}
}

func TestVMInterruptUpgradeRollsBack(t *testing.T) {
	e, f := runningVM(t)
	checking := false
	interruptOn(t, e, f, func(l string) bool {
		if strings.Contains(l, "systemctl restart "+guest.CheckUnit) {
			checking = true
			return false
		}
		return checking && strings.Contains(l, "@@lr-boot")
	})
	bin := filepath.Join(t.TempDir(), "cp")
	if err := os.WriteFile(bin, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", bin)
	if code == exitOK || !strings.Contains(errs, "interrupted;") || strings.Contains(errs, errIsolation.Error()) {
		t.Fatalf("%d %q %q", code, out, errs)
	}
	if !strings.Contains(out, "Rolling back") {
		t.Errorf("not rolled back: %q", out)
	}
}

// The child has no signal listener of its own, so an unheld second interrupt kills it.
func TestVMInterruptTwiceFinishesRollback(t *testing.T) {
	const child = "LR_TEST_SECOND_INTERRUPT"
	if os.Getenv(child) == "" {
		c := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestVMInterruptTwiceFinishesRollback$") //nolint:gosec // this test binary
		c.Env = append(os.Environ(), child+"=1")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	e, f := runningVM(t)
	sent, checking := 0, false
	f.hook = func(line string) {
		checking = checking || strings.Contains(line, "systemctl restart "+guest.CheckUnit)
		if (sent == 0 && checking && strings.Contains(line, "@@lr-boot")) || (sent == 1 && strings.Contains(line, "data.restore")) {
			sent++
			if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	e.runner = cancellingLima{f}
	runVMCmd(e, nil, "upgrade", "--control-plane-bin", fakeBin(t))
	s, err := e.load()
	if err != nil || sent != 2 || s.UpgradeBackup == nil || s.UpgradeBackup.Result != vmUpgradeRolledBack {
		t.Fatalf("sent %d err %v record %+v", sent, err, s.UpgradeBackup)
	}
}

// As above, the child has no listener of its own, so an unheld second interrupt kills it.
func TestVMInterruptTwiceExportRestartsControlPlane(t *testing.T) {
	const child = "LR_TEST_EXPORT_SECOND_INTERRUPT"
	if os.Getenv(child) == "" {
		c := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestVMInterruptTwiceExportRestartsControlPlane$") //nolint:gosec // this test binary
		c.Env = append(os.Environ(), child+"=1")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	e, f := runningVM(t)
	sent := 0
	f.hook = func(line string) {
		if (sent == 0 && strings.Contains(line, "tar -C")) || (sent == 1 && strings.Contains(line, "systemctl start "+vmGuestUnit)) {
			sent++
			if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	e.runner = cancellingLima{f}
	code, _, errs := runVMCmd(e, nil, "export", filepath.Join(t.TempDir(), "b.tar"))
	if code == exitOK || sent != 2 {
		t.Fatalf("sent %d code %d %q", sent, code, errs)
	}
}

func TestVMInterruptInitDuringCreate(t *testing.T) {
	e, f := testVM(t)
	bin := filepath.Join(t.TempDir(), "cp")
	if err := os.WriteFile(bin, []byte("x"), 0o700); err != nil { //nolint:gosec // a fake executable the test runs
		t.Fatal(err)
	}
	interruptOn(t, e, f, func(l string) bool { return strings.HasPrefix(l, "create ") })
	code, _, errs := runVMCmd(e, nil, "init", "--control-plane-bin", bin)
	if code == exitOK || !strings.Contains(errs, "to continue run") || !strings.Contains(errs, bin) {
		t.Fatalf("%d %q", code, errs)
	}
	calls := strings.Join(f.calls, "\n")
	if !strings.Contains(calls, "delete --force "+vmInstance) || strings.Contains(calls, "start ") {
		t.Fatalf("half created VM left behind:\n%s", calls)
	}
	if s, err := e.load(); err != nil || !s.SetupIncomplete() {
		t.Fatalf("must not look finished: %+v %v", s, err)
	}
}
