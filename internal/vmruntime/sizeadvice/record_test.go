package sizeadvice

import (
	"testing"
	"time"
)

func TestRecordKeepsOnePerIntervalAndCaps(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var h []Reading
	for i := range 100 {
		used := 100
		if i == 50 {
			used = 900
		}
		h = Record(h, Reading{At: start.Add(time.Duration(i) * time.Millisecond), UsedMiB: used, SizeMiB: 2048}, time.Hour, time.Minute, 3)
	}
	if len(h) != 1 || h[0].UsedMiB != 900 {
		t.Fatalf("%+v", h)
	}
	if got := Record(h, Reading{At: start.Add(time.Second), OOMKills: 1, SizeMiB: 2048}, time.Hour, time.Minute, 3); len(got) != 2 {
		t.Fatalf("a kill must be kept at once: %+v", got)
	}
	for i := range 10 {
		h = Record(h, Reading{At: start.Add(time.Duration(i+1) * 2 * time.Minute), SizeMiB: 2048}, time.Hour, time.Minute, 3)
	}
	if len(h) != 3 {
		t.Fatalf("cap: %d", len(h))
	}
	if got := Record(h, Reading{At: start.Add(time.Hour), SizeMiB: 4096}, time.Hour, time.Minute, 3); len(got) != 1 {
		t.Fatalf("new size: %d", len(got))
	}
}
