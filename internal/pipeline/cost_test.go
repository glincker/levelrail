package pipeline

import "testing"

func TestCostMicros(t *testing.T) {
	cases := []struct{ secs, rate, want int64 }{
		{0, 2000, 0}, {60, 0, 0}, {-5, 2000, 0}, {60, 2000, 2000}, {90, 2000, 3000}, {1, 2000, 33}, {600, 1_000_000_000, 10_000_000_000},
	}
	for _, c := range cases {
		if got := CostMicros(c.secs, c.rate); got != c.want {
			t.Errorf("CostMicros(%d, %d) = %d, want %d", c.secs, c.rate, got, c.want)
		}
	}
}

func TestComputeSecondsCountsParallelJobs(t *testing.T) {
	got := ComputeSeconds([]JobSample{{DurationSeconds: 60}, {DurationSeconds: 120}, {DurationSeconds: -3}})
	if got != 180 {
		t.Fatalf("ComputeSeconds = %d, want 180", got)
	}
}

func TestInsightsPriceRuns(t *testing.T) {
	runs := []RunSample{
		{RunID: "b", Number: 2, Status: sampleOK, DurationSeconds: 70, Jobs: []JobSample{{Key: "t", Status: sampleOK, DurationSeconds: 60}, {Key: "l", Status: sampleOK, DurationSeconds: 60}}},
		{RunID: "a", Number: 1, Status: sampleOK, DurationSeconds: 60, Jobs: []JobSample{{Key: "t", Status: sampleOK, DurationSeconds: 60}}},
	}
	in := ComputeInsights(runs)
	in.PriceRuns(0)
	if in.CostMicros != 0 || in.Trend[0].CostMicros != 0 || in.Trend[0].ComputeSeconds != 60 {
		t.Fatalf("rate 0 must price nothing: %+v", in)
	}
	in.PriceRuns(2000)
	if in.RateMicros != 2000 || in.Trend[0].CostMicros != 2000 || in.Trend[1].CostMicros != 4000 || in.CostMicros != 6000 {
		t.Fatalf("priced trend wrong: %+v", in)
	}
}
