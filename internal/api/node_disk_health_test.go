package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestRisingCounters(t *testing.T) {
	now := time.Now()
	v := func(n int64) *int64 { return &n }
	readings := []store.DiskReading{
		{At: now.Add(-100 * time.Hour), Pending: v(0), Reallocated: v(0)},
		{At: now.Add(-2 * time.Hour), Pending: v(1), Reallocated: v(4)},
		{At: now.Add(-time.Hour), Pending: v(3), Reallocated: v(4)},
	}
	got := risingCounters(readings, now.Add(-24*time.Hour))
	if len(got) != 1 || got[0] != "pending" {
		t.Fatalf("rising = %v, want pending only", got)
	}
}
