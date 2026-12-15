package costbudget

import "testing"

func flat(n int, v float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func TestDetectAnomalies(t *testing.T) {
	opts := AnomalyOptions{Multiplier: 3, MinAmount: 5, BaselineDays: 14}
	spike := append(flat(14, 2), 12)
	tests := []struct {
		name   string
		series map[string][]float64
		opts   AnomalyOptions
		keys   []string
	}{
		{"flat", map[string][]float64{"web": flat(15, 4)}, opts, nil},
		{"spike", map[string][]float64{"web": spike, "api": flat(15, 1)}, opts, []string{"total", "web"}},
		{"small spike under minimum", map[string][]float64{"web": append(flat(14, 0.5), 3)}, opts, nil},
		{"short history", map[string][]float64{"web": {2, 2, 30}}, opts, nil},
		{"off", map[string][]float64{"web": spike}, AnomalyOptions{BaselineDays: 14}, nil},
		{"new app without baseline", map[string][]float64{"web": append(flat(14, 0), 50)}, opts, nil},
	}
	for _, tc := range tests {
		got := DetectAnomalies("2026-12-13", tc.series, tc.opts)
		if len(got) != len(tc.keys) {
			t.Fatalf("%s: got %+v, want keys %v", tc.name, got, tc.keys)
		}
		for i, k := range tc.keys {
			if got[i].Key != k {
				t.Fatalf("%s: key %d = %s, want %s", tc.name, i, got[i].Key, k)
			}
		}
	}
}

func TestDetectAnomaliesNamesTopDriver(t *testing.T) {
	series := map[string][]float64{"web": append(flat(14, 2), 12), "api": append(flat(14, 2), 3)}
	got := DetectAnomalies("d", series, AnomalyOptions{Multiplier: 2, MinAmount: 5, BaselineDays: 14})
	if got[0].Key != TotalKey || got[0].Driver != "web" || got[0].DriverDelta != 10 {
		t.Fatalf("total anomaly = %+v", got[0])
	}
}

func TestDetectRecentJudgesEachDay(t *testing.T) {
	days := []string{"d1", "d2", "d3", "d4", "d5", "d6"}
	series := map[string][]float64{"web": {2, 2, 2, 2, 20, 2}}
	got := DetectRecent(days, series, AnomalyOptions{Multiplier: 3, MinAmount: 5, BaselineDays: 14}, 1)
	if len(got) != 0 {
		t.Fatalf("today is calm, got %+v", got)
	}
	got = DetectRecent(days, series, AnomalyOptions{Multiplier: 3, MinAmount: 5, BaselineDays: 14}, 2)
	if len(got) == 0 || got[0].Day != "d5" {
		t.Fatalf("want the d5 spike, got %+v", got)
	}
}
