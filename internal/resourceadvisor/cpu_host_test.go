package resourceadvisor

import (
	"strings"
	"testing"
	"time"
)

func TestCPUFindingsStealAndBusy(t *testing.T) {
	now := time.Now()
	series := func(v float64) []Sample {
		return []Sample{{At: now.Add(-10 * time.Minute), Value: v}, {At: now.Add(-time.Minute), Value: v}}
	}
	since := now.Add(-time.Hour)
	got := cpuFindings(Node{ID: "n", CPUBusy: series(40), CPUSteal: series(20)}, DefaultThresholds(), since)
	if len(got) != 1 || got[0].Kind != KindHostCPUSteal || !strings.Contains(got[0].Why, "oversold") {
		t.Fatalf("findings = %+v", got)
	}
	if got := cpuFindings(Node{ID: "n"}, DefaultThresholds(), since); len(got) != 0 {
		t.Fatalf("unknown CPU must not report: %+v", got)
	}
}
