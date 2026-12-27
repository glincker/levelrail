package main

import (
	"strings"
	"testing"
)

func TestVMAdvice(t *testing.T) {
	for name, c := range map[string]struct {
		r    vmStatusReport
		want string
	}{
		"stopped":    {vmStatusReport{State: "stopped"}, "vm start"},
		"busy":       {vmStatusReport{State: "stopped", Operation: "start"}, ""},
		"unfinished": {vmStatusReport{State: "stopped", SetupIncomplete: true}, ""},
		"low disk":   {vmStatusReport{State: "running", DiskGiB: 30, DiskUsage: "Used Size Use% 28G 30G 93%"}, "disk gc --apply"},
		"fine":       {vmStatusReport{State: "running", DiskUsage: "Used Size Use% 1G 30G 4%"}, ""},
		"no reading": {vmStatusReport{State: "running"}, ""},
	} {
		got := vmNext(c.r)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestVMStatusPrintsNext(t *testing.T) {
	e, f := runningVM(t)
	f.status = "Stopped"
	code, out, errs := runVMCmd(e, nil, "status")
	if code != exitOK || !strings.Contains(out, "Next:") || !strings.Contains(out, "vm start") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
}
