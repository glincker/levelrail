package api

import "testing"

func TestEvacPriorityReadsLabel(t *testing.T) {
	cases := []struct {
		labels map[string]string
		want   int
	}{
		{nil, 0},
		{map[string]string{evacPriorityLabel: "7"}, 7},
		{map[string]string{evacPriorityLabel: " 3 "}, 3},
		{map[string]string{evacPriorityLabel: "high"}, 0},
	}
	for _, tc := range cases {
		if got := evacPriority(tc.labels); got != tc.want {
			t.Errorf("%v: got %d want %d", tc.labels, got, tc.want)
		}
	}
}
