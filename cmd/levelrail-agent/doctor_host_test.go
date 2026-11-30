package main

import (
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/nodepreflight"
)

func TestJudgeEngineMode(t *testing.T) {
	for _, tt := range []struct {
		osType string
		err    error
		want   string
	}{
		{"linux", nil, nodepreflight.StatusPass},
		{"windows", nil, nodepreflight.StatusFail},
		{"", errors.New("pipe closed"), nodepreflight.StatusUnknown},
	} {
		if got := judgeEngineMode(tt.osType, tt.err); got.Status != tt.want {
			t.Errorf("judgeEngineMode(%q, %v) = %s, want %s", tt.osType, tt.err, got.Status, tt.want)
		}
	}
}

func TestSleepCheckFromPowercfg(t *testing.T) {
	const out = "    Possible Settings units: Seconds\r\n    Current AC Power Setting Index: 0x00000708\r\n    Current DC Power Setting Index: 0x00000000\r\n"
	idle, known := parseACStandby(out)
	if !known || idle != 30*time.Minute {
		t.Fatalf("parseACStandby = %s %v, want 30m", idle, known)
	}
	if c := judgeSleep(idle, known); c.Status != nodepreflight.StatusWarn || c.FixCommand == "" {
		t.Fatalf("sleeping machine: %+v", c)
	}
	if c := judgeSleep(0, true); c.Status != nodepreflight.StatusPass {
		t.Fatalf("never sleeps: %+v", c)
	}
	if _, known := parseACStandby("Aktueller Index: 0x0"); known {
		t.Fatal("a localized output must be unknown, not guessed")
	}
	if c := judgeSleep(0, false); c.Status != nodepreflight.StatusUnknown {
		t.Fatalf("unknown: %+v", c)
	}
}
