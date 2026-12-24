//go:build !windows

package main

import (
	"strings"
	"syscall"
	"testing"
)

func TestRestoreAsNewSwitchInterruptPutsOldVolumeBack(t *testing.T) {
	s := &volumeSwitchServer{volumes: dataVolume(), outcome: "in_progress"}
	sent := false
	s.onCall = func(call string) {
		if call == "GET /deploys/d1" && !sent {
			sent = true
			_ = syscall.Kill(syscall.Getpid(), syscall.SIGINT)
		}
	}
	code, stdout, stderr := runVolumeSwitch(t, s, "--yes", "--app-yaml-checked")
	if code != exitInterrupted || !strings.Contains(stderr, "interrupted before") || !strings.Contains(stderr, "set back to") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q, want an interrupted switch", code, stdout, stderr)
	}
	if s.volumes[0].Name != "data" || s.live[0].Name != "data" {
		t.Errorf("app volumes = %+v, running = %+v, want data", s.volumes, s.live)
	}
	if last := s.calls[len(s.calls)-1]; last != "POST /volumes/data/backup-schedule/resume" {
		t.Errorf("last call = %q, want the schedule resumed", last)
	}
}
