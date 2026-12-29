package diskhistory

import (
	"testing"
	"time"
)

func TestScoreSteadyGrowthLandsInRange(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var samples []Sample
	for d := range 20 {
		samples = append(samples, Sample{At: start.AddDate(0, 0, d), TotalBytes: 1 << 30, FreeBytes: 1<<30 - int64(d)*1024})
	}
	got := Score(samples, 30, 7, 7)
	// Days 6 to 12 have both enough history and a sample 7 days later.
	if got == nil || got.Checks != 7 || got.MeanAbsErrorBytes > 1 {
		t.Fatalf("track record = %+v", got)
	}
}

func TestScoreNeedsALaterSample(t *testing.T) {
	if got := Score([]Sample{{At: time.Now(), TotalBytes: 10, FreeBytes: 5}}, 30, 1, 7); got != nil {
		t.Fatalf("track record = %+v", got)
	}
}
