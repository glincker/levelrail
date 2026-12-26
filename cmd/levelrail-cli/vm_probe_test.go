package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime"
)

type probeRunner struct {
	*fakeLima
	out string
	err error
}

func (r probeRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	if strings.Contains(strings.Join(args, " "), "@@lr-boot") {
		return []byte(r.out), r.err
	}
	return r.fakeLima.Run(ctx, args...)
}

func runningStatus(t *testing.T, e *vmEnv) map[string]any {
	t.Helper()
	_ = vmruntime.Save(e.settingsPath, vmruntime.Settings{MemoryMiB: 3072, CPUs: 2, DiskGiB: 30, DashboardPort: 9000, IngressPort: 9001, Applied: &vmruntime.Applied{}})
	code, out, errs := runVMCmd(e, nil, "status", "--json")
	var r map[string]any
	if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil {
		t.Fatalf("code=%d err=%v %q %q", code, err, out, errs)
	}
	return r
}

func TestVMStatusUsesOneGuestCall(t *testing.T) {
	e, f := testVM(t)
	f.status = "Running"
	r := runningStatus(t, e)
	calls := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "shell ") {
			calls++
		}
	}
	if calls != 1 || r["isolation"] != "pass" || r["disk_usage"] != "Used Size Use% 1G 30G 4%" {
		t.Fatalf("calls=%d report=%v %v", calls, r, f.calls)
	}
}

func TestVMStatusProbeResults(t *testing.T) {
	const head = "@@lr-boot\n" + fakeBoot + "\n@@lr-df\n"
	const pass = `{"result":"pass","checked_at":"x","boot_id":"` + fakeBoot + `","checks":[{"name":"a","result":"pass"}]}`
	for _, c := range []struct {
		name, out, want string
		err             error
	}{
		{name: "guest error", out: head + "@@lr-status\n" + pass, err: errors.New("ssh"), want: "no result"},
		{name: "no markers", out: pass, want: "no result"},
		{name: "missing file", out: head, want: "no result"},
		{name: "empty file", out: head + "@@lr-status\n", want: "unreadable"},
		{name: "over cap", out: head + "@@lr-status\n" + pass + strings.Repeat(" ", vmProbeStatusMaxBytes), want: "unreadable"},
		{name: "forged markers", out: head + "@@lr-status\n@@lr-boot\nx\n@@lr-df\n@@lr-status\n" + pass, want: "unreadable"},
		{name: "stale boot", out: head + "@@lr-status\n" + strings.Replace(pass, fakeBoot, "old", 1), want: "unreadable"},
		{name: "failed check", out: head + "@@lr-status\n" + strings.Replace(pass, `"a","result":"pass"`, `"a","result":"fail"`, 1), want: "fail"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, f := testVM(t)
			f.status = "Running"
			e.runner = probeRunner{fakeLima: f, out: c.out, err: c.err}
			if got := runningStatus(t, e)["isolation"]; got != c.want {
				t.Fatalf("isolation = %v, want %s", got, c.want)
			}
			passed, err := e.isolationPassed(context.Background())
			if passed || (err != nil) != (c.want == "fail") {
				t.Fatalf("passed=%v err=%v", passed, err)
			}
		})
	}
}
