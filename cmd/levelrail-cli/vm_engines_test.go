package main

import (
	"testing"
	"time"
)

func TestParseMemoryReading(t *testing.T) {
	r, ok := parseMemoryReading("MemTotal: 4096000 kB\nMemAvailable: 1024000 kB\noom_kill 2\n", time.Unix(1, 0))
	if !ok || r.UsedMiB != 3000 || r.OOMKills != 2 {
		t.Fatalf("%v %+v", ok, r)
	}
	if _, ok := parseMemoryReading("nothing", time.Unix(1, 0)); ok {
		t.Fatal("accepted")
	}
}
