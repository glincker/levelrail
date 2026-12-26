package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestVMGateAnswersInJSON(t *testing.T) {
	off := vmEnvMap(nil)
	for name, run := range map[string]func(out, errb *bytes.Buffer) int{
		"vm":      func(o, e *bytes.Buffer) int { return runVM("cli", []string{"status", "--json"}, o, e, off) },
		"vm lima": func(o, e *bytes.Buffer) int { return runVM("cli", []string{"lima", "status", "--json"}, o, e, off) },
		"ports": func(o, e *bytes.Buffer) int {
			return run("cli", []string{"ports", "--runtime", "vm", "--json"}, o, e, off)
		},
	} {
		var out, errb bytes.Buffer
		code := run(&out, &errb)
		var got jsonError
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Errorf("%s: stdout %q stderr %q: %v", name, out.String(), errb.String(), err)
			continue
		}
		if code != exitUsage || got.ExitCode != exitUsage || got.Code != errCodeValidation || !strings.Contains(got.Error, "APP_VM_EXPERIMENTAL=on") {
			t.Errorf("%s: code %d body %+v", name, code, got)
		}
	}
}

func TestVMCommandWorksAsWritten(t *testing.T) {
	on := vmEnvMap(map[string]string{"APP_VM_EXPERIMENTAL": "on"})
	for want, got := range map[string]string{
		"APP_VM_EXPERIMENTAL=on cli vm login": vmCommand("cli", "login", vmEnvMap(nil)),
		"cli vm login":                        vmCommand("cli", "login", on),
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	t.Setenv("APP_VM_EXPERIMENTAL", "")
	if got := loginFix("cli", apiclient.LocalProfile, ""); got != "APP_VM_EXPERIMENTAL=on cli vm login" {
		t.Errorf("loginFix = %q", got)
	}
}
