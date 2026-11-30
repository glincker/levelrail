//go:build windows

package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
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

func TestCheckInstallLocationNeedsProgramFiles(t *testing.T) {
	pf, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkInstallLocation(filepath.Join(pf, "Levelrail", "levelrail-agent.exe")); err != nil {
		t.Fatalf("Program Files path refused: %v", err)
	}
	for _, bad := range []string{filepath.Join(t.TempDir(), "levelrail-agent.exe"), filepath.Join(pf+"-evil", "levelrail-agent.exe")} {
		if err := checkInstallLocation(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestPrepareStateDirProtectsOperatorFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "agent")
	t.Setenv("APP_AGENT_IDENTITY_FILE", filepath.Join(dir, "id.json"))
	if err := prepareStateDir(); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sd.String(), "D:P") {
		t.Fatalf("state folder DACL = %s", sd)
	}
}
