package main

import (
	"slices"
	"sync/atomic"
	"testing"
)

func TestParallelMapKeepsOrderAndLimit(t *testing.T) {
	t.Setenv(parallelReadsEnv, "2")
	var running, peak atomic.Int32
	got := parallelMap([]int{1, 2, 3, 4, 5}, func(n int) int {
		now := running.Add(1)
		defer running.Add(-1)
		for {
			old := peak.Load()
			if now <= old || peak.CompareAndSwap(old, now) {
				break
			}
		}
		return n * 10
	})
	if want := []int{10, 20, 30, 40, 50}; !slices.Equal(got, want) {
		t.Errorf("results = %v, want %v", got, want)
	}
	if p := peak.Load(); p > 2 {
		t.Errorf("peak concurrency = %d, want at most 2", p)
	}
}
