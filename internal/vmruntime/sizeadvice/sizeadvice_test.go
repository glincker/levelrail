package sizeadvice

import (
	"testing"
	"time"
)

func TestAdvise(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := Limits{Window: 72 * time.Hour, MinReadings: 3, LowPercent: 40, StepMiB: 1024, MinMiB: 2048, MaxMiB: 8192}
	at := func(hoursAgo, used, oom int) Reading {
		return Reading{At: now.Add(-time.Duration(hoursAgo) * time.Hour), UsedMiB: used, OOMKills: oom}
	}
	for _, tc := range []struct {
		name string
		h    []Reading
		size int
		want int
	}{
		{"one reading", []Reading{at(1, 100, 3)}, 4096, 0},
		{"out of memory", []Reading{at(2, 100, 0), at(1, 100, 1)}, 4096, 5120},
		{"steady low", []Reading{at(60, 900, 0), at(30, 900, 0), at(1, 900, 0)}, 4096, 3072},
		{"short history", []Reading{at(3, 900, 0), at(2, 900, 0), at(1, 900, 0)}, 4096, 0},
		{"at the limit", []Reading{at(2, 100, 0), at(1, 100, 1)}, 8192, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, _, _ := Advise(tc.h, tc.size, l, now); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}
