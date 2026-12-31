package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestLowDiskAdviceCanBeFollowed(t *testing.T) {
	e, _ := runningVM(t)
	e.freeDisk = func(string) (int64, error) { return 1 << 30, nil }
	var w bytes.Buffer
	err := e.checkStartDisk(false, &w, vmEnvMap(nil))
	if err == nil || strings.Index(err.Error(), "vm reclaim") < strings.Index(err.Error(), "--allow-low-disk") {
		t.Fatalf("reclaim needs a started VM: %v", err)
	}
	if err := e.checkStartDisk(true, &w, vmEnvMap(nil)); err != nil || !strings.Contains(w.String(), "vm reclaim") {
		t.Fatalf("%v %q", err, w.String())
	}
}

func TestMemoryPressureWarnsOnly(t *testing.T) {
	e, _ := runningVM(t)
	for level, want := range map[int]bool{1: false, 2: true, 4: true, -1: false} {
		e.pressure = func() (int, error) {
			if level < 0 {
				return 0, errors.New("unreadable")
			}
			return level, nil
		}
		var w bytes.Buffer
		e.warnMemoryPressure(&w)
		if got := strings.Contains(w.String(), "vm set memory"); got != want {
			t.Errorf("level %d: %q", level, w.String())
		}
	}
}
