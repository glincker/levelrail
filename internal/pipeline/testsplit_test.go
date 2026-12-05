package pipeline

import (
	"fmt"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSplitShardsCoverInput(t *testing.T) {
	many := []string{}
	for i := range 37 {
		many = append(many, fmt.Sprintf("pkg/t%02d_test.go", i))
	}
	cases := []struct {
		name    string
		tests   []string
		timings []store.PipelineTestTiming
		total   int
		timed   bool
	}{
		{"no history", many, nil, 4, false},
		{"unrelated history", many, []store.PipelineTestTiming{{Name: "gone", DurationMS: 5}}, 3, false},
		{"partial history", many, []store.PipelineTestTiming{{Suite: "pkg/t00_test.go", Name: "A", DurationMS: 9000}, {Suite: "pkg/t01_test.go", Name: "B", DurationMS: 1}}, 5, true},
		{"more shards than tests", []string{"a", "b"}, nil, 6, false},
		{"duplicates", []string{"a", "a", "b"}, []store.PipelineTestTiming{{Name: "a", DurationMS: 3}}, 2, true},
		{"one shard", many, nil, 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := planSplit(tc.tests, splitWeights(tc.tests, tc.timings), tc.total)
			if plan.Timed != tc.timed {
				t.Fatalf("timed = %v, want %v", plan.Timed, tc.timed)
			}
			var union []string
			for i := 1; i <= tc.total; i++ {
				union = append(union, shardTests(tc.tests, plan, i, tc.total)...)
			}
			slices.Sort(union)
			want := slices.Clone(tc.tests)
			slices.Sort(want)
			if want = slices.Compact(want); !slices.Equal(union, want) {
				t.Fatalf("union = %v, want %v", union, want)
			}
		})
	}
}

func TestSplitBalancesAndKeepsNewTests(t *testing.T) {
	tests := []string{"slow", "a", "b", "c"}
	plan := planSplit(tests, map[string]int64{"slow": 90, "a": 30, "b": 30, "c": 30}, 2)
	if got := shardTests(tests, plan, plan.Shards["slow"], 2); !slices.Equal(got, []string{"slow"}) {
		t.Fatalf("slow shard = %v", got)
	}
	grown := append(slices.Clone(tests), "new1", "new2", "new3")
	n := len(shardTests(grown, plan, 1, 2)) + len(shardTests(grown, plan, 2, 2))
	if n != len(grown) {
		t.Fatalf("ran %d of %d tests", n, len(grown))
	}
	w := splitWeights([]string{"./tests/test_a.py"}, []store.PipelineTestTiming{{Class: "tests.test_a", Name: "x", DurationMS: 7}})
	if w["./tests/test_a.py"] != 7 {
		t.Fatalf("module match = %v", w)
	}
}
