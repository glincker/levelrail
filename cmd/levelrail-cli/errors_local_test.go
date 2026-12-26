package main

import (
	"net/url"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/vmruntime"
)

func TestErrorsLocalAdvice(t *testing.T) {
	vmPath := filepath.Join(t.TempDir(), "vm", "settings.json")
	if err := vmruntime.Save(vmPath, vmruntime.Settings{DashboardPort: 18080}); err != nil {
		t.Fatal(err)
	}
	old := vmSettingsPath
	vmSettingsPath = func() (string, error) { return vmPath, nil }
	t.Cleanup(func() { vmSettingsPath = old })
	devDir := t.TempDir()
	if err := localmode.SavePorts(devDir, localmode.Ports{Dashboard: 19090, HTTP: 19080, HTTPS: 19443}); err != nil {
		t.Fatal(err)
	}
	env := func(k string) (string, bool) { return devDir, k == envDevDataDir }

	for server, want := range map[string]string{
		"http://127.0.0.1:18080":         "APP_VM_EXPERIMENTAL=on cli vm start",
		"http://app.localhost:19090":     "cli dev",
		"http://127.0.0.1:1":             "",
		"https://server.example.com:443": "",
	} {
		_, next, ok := localServerAdvice("cli", server, env)
		if next != want || ok != (want != "") {
			t.Errorf("%s: next %q ok %v, want %q", server, next, ok, want)
		}
	}
}

func TestErrorsLocalTransportGuidanceSkipsJSON(t *testing.T) {
	vmPath := filepath.Join(t.TempDir(), "settings.json")
	if err := vmruntime.Save(vmPath, vmruntime.Settings{DashboardPort: 18080}); err != nil {
		t.Fatal(err)
	}
	old, oldText := vmSettingsPath, textErrorOutput
	vmSettingsPath = func() (string, error) { return vmPath, nil }
	t.Cleanup(func() { vmSettingsPath, textErrorOutput = old, oldText })
	err := &url.Error{Op: "Get", URL: "http://127.0.0.1:18080/x", Err: syscall.ECONNREFUSED}

	for _, text := range []bool{true, false} {
		textErrorOutput = text
		_, _, next, ok := transportGuidance("cli", err)
		if !ok || len(next) != 1 || strings.Contains(next[0], "vm start") != text {
			t.Errorf("text=%v: next %v", text, next)
		}
	}
}
