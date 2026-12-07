package footprint

import (
	"context"
	"math"
	"runtime/debug"
	"testing"
)

func TestApplyLiveMemLimit_FixedMiBWinsOverPercent(t *testing.T) {
	prev := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(prev) })
	mb := 512
	live := &LiveSettings{
		MemLimitPercent: func(context.Context) int { return 0 },
		MemLimitMB:      func(context.Context) int { return mb },
	}
	lastMB, lastPct := applyLiveMemLimit(context.Background(), live, nil, -1, -1)
	if got := debug.SetMemoryLimit(-1); got != 512<<20 || lastMB != 512 {
		t.Fatalf("fixed limit: got %d bytes, lastMB %d", got, lastMB)
	}
	mb = 64 // under the floor, so the percent setting (0, lifted) decides
	lastMB, _ = applyLiveMemLimit(context.Background(), live, nil, lastMB, lastPct)
	if got := debug.SetMemoryLimit(-1); got != math.MaxInt64 || lastMB != 0 {
		t.Fatalf("fallback to percent: got %d bytes, lastMB %d", got, lastMB)
	}
}
