package cliupdate

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func autoFor(t *testing.T, f *fakeServer, exe string) Auto {
	t.Helper()
	return Auto{Source: f.source(), Current: "v1.0.0", ExePath: exe, Dir: t.TempDir(), Interval: time.Hour, Verify: okVerify}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // test fixture
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAutoEligible(t *testing.T) {
	for _, tc := range []struct {
		method, exe, current, goos string
		want                       bool
	}{
		{MethodBinary, "/home/u/bin/cli", "v1.0.0", "linux", true},
		{MethodBinary, "/home/u/bin/cli", "dev", "linux", false},
		{MethodBinary, "/home/u/bin/cli", "v1.0.0", "windows", false},
		{MethodBinary, "/usr/bin/cli", "v1.0.0", "linux", false},
		{MethodBinary, "/nix/store/x/bin/cli", "v1.0.0", "linux", false},
		{MethodNPM, "/home/u/bin/cli", "v1.0.0", "linux", false},
		{MethodBrew, "/home/u/bin/cli", "v1.0.0", "darwin", false},
		{MethodApp, "/home/u/bin/cli", "v1.0.0", "darwin", false},
	} {
		if got := AutoEligible(tc.method, tc.exe, tc.current, tc.goos); got != tc.want {
			t.Errorf("AutoEligible(%q, %q, %q, %q) = %v", tc.method, tc.exe, tc.current, tc.goos, got)
		}
	}
}

func TestAutoPlanThrottlesAndSkipsOlderOrHeld(t *testing.T) {
	f := newFakeServer(t, listing, nil)
	a := autoFor(t, f, setup(t))
	if got := a.Plan(context.Background()); got != "v1.2.0" {
		t.Fatalf("plan = %q", got)
	}
	if got := a.Plan(context.Background()); got != "" {
		t.Fatalf("throttled plan = %q", got)
	}
	for _, current := range []string{"v1.2.0", "v1.9.0"} {
		b := autoFor(t, f, a.ExePath)
		b.Current = current
		if got := b.Plan(context.Background()); got != "" {
			t.Errorf("plan from %s = %q", current, got)
		}
	}
	held := autoFor(t, f, a.ExePath)
	HoldVersion(held.Dir, "v1.2.0")
	if got := held.Plan(context.Background()); got != "" {
		t.Errorf("held plan = %q", got)
	}
}

func TestAutoApplyBadSignatureAndRollbackHold(t *testing.T) {
	f := newFakeServer(t, listing, map[string]fakeRelease{"v1.2.0": {binary: fakeBinary("v1.2.0"), bundle: true}})
	exe := setup(t)
	a := autoFor(t, f, exe)
	a.Verify = func(context.Context, string, string) (string, error) { return "", errors.New("bad signature") }
	if _, err := a.Apply(context.Background(), "v1.2.0"); err == nil {
		t.Fatal("expected a signature error")
	}
	if mustRead(t, exe) != fakeBinary("v1.0.0") {
		t.Fatal("binary changed")
	}

	a.Verify = okVerify
	res, err := a.Apply(context.Background(), "v1.2.0")
	if err != nil || res.Action != ActionUpdated {
		t.Fatalf("apply = %+v, %v", res, err)
	}
	// A copy that still thinks it is v1.0.0 finds the file already swapped and leaves it.
	if res, err = a.Apply(context.Background(), "v1.2.0"); err != nil || res.Action != ActionUpToDate {
		t.Fatalf("second apply = %+v, %v", res, err)
	}
	// Running v1.0.0 again after installing v1.2.0 means it was rolled back.
	if got := a.Plan(context.Background()); got != "" {
		t.Fatalf("plan after rollback = %q", got)
	}
}

func TestLockSwapIsExclusive(t *testing.T) {
	exe := setup(t)
	unlock, err := LockSwap(exe)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LockSwap(exe); !errors.Is(err, ErrSwapBusy) {
		t.Fatalf("second lock = %v", err)
	}
	unlock()
	again, err := LockSwap(exe)
	if err != nil {
		t.Fatal(err)
	}
	again()
}
