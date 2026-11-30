//go:build windows

package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestWindowsDefaultIdentityFile(t *testing.T) {
	env := map[string]string{"ProgramData": `D:\PD`}
	got := windowsDefaultIdentityFile(func(k string) string { return env[k] })
	if got != `D:\PD\Levelrail\agent\levelrail-agent-identity.json` {
		t.Fatalf("got %s", got)
	}
	if got := windowsDefaultIdentityFile(func(string) string { return "" }); !strings.HasPrefix(got, `C:\ProgramData\Levelrail\agent\`) {
		t.Fatalf("fallback got %s", got)
	}
}

func TestServiceRecoveryActionsBackOff(t *testing.T) {
	acts := serviceRecoveryActions()
	if len(acts) != 3 {
		t.Fatalf("got %d actions", len(acts))
	}
	var prev time.Duration
	for _, a := range acts {
		if a.Delay <= prev {
			t.Fatalf("delays do not back off: %+v", acts)
		}
		prev = a.Delay
	}
}

func TestRunServiceCommandUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runServiceCommand(nil, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "usage") {
		t.Fatalf("no args: code %d, stderr %q", code, errOut.String())
	}
	errOut.Reset()
	if code := runServiceCommand([]string{"restart"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "unknown service command") {
		t.Fatalf("bad verb: code %d, stderr %q", code, errOut.String())
	}
}
