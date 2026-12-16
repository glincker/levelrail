package application

import (
	"strconv"
	"testing"
)

func TestProbeHistoryRingKeepsNewest(t *testing.T) {
	cases := []struct {
		name           string
		record, keep   int
		ask, want      int
		oldest, newest string
	}{
		{"under limit", 2, 3, 10, 2, "0", "1"},
		{"over limit", 5, 3, 10, 3, "2", "4"},
		{"asks fewer", 5, 5, 2, 2, "3", "4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := NewLivenessTracker()
			for i := range tc.record {
				tr.RecordProbe("app", ProbeSample{Target: strconv.Itoa(i)}, tc.keep)
			}
			got := tr.ProbeHistory("app", tc.ask)
			if len(got) != tc.want || got[0].Target != tc.oldest || got[len(got)-1].Target != tc.newest {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestProbeHistoryClearedWhenAppHasNoContainers(t *testing.T) {
	tr := NewLivenessTracker()
	tr.RecordProbe("app", ProbeSample{Target: "app-1"}, 10)
	tr.RecordProbe("other", ProbeSample{Target: "other-1"}, 10)
	tr.retain("app", nil)
	if got := tr.ProbeHistory("app", 10); len(got) != 0 {
		t.Fatalf("history kept after the last container went: %+v", got)
	}
	if got := tr.ProbeHistory("other", 10); len(got) != 1 {
		t.Fatalf("another app's history was touched: %+v", got)
	}
}
