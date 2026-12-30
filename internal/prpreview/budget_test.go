package prpreview

import (
	"strings"
	"testing"
)

func TestOverBudget(t *testing.T) {
	one := Cost{MemoryBytes: 512 << 20, NanoCPUs: 500_000_000}
	cases := []struct {
		name         string
		budget, used Cost
		want         string
	}{
		{"off", Cost{}, one.Add(one), ""},
		{"exact fit", Cost{MemoryBytes: 1024 << 20, NanoCPUs: 1_000_000_000}, one, ""},
		{"memory full", Cost{MemoryBytes: 1000 << 20}, one, "memory budget is 1000 MiB"},
		{"cpu full", Cost{NanoCPUs: 900_000_000}, one, "CPU budget is 900 millicores"},
	}
	for _, tc := range cases {
		got := OverBudget(tc.budget, tc.used, one)
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
			t.Errorf("%s: OverBudget = %q, want %q", tc.name, got, tc.want)
		}
	}
}
