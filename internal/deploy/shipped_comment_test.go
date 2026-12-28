package deploy

import (
	"slices"
	"testing"
)

func TestShippedRefs(t *testing.T) {
	tests := []struct {
		gitlab bool
		in     string
		want   []int
	}{
		{in: "feat: login (#12)\n\nCloses #7, fixes #12", want: []int{12, 7}},
		{in: "Merge pull request #5 from a/b", want: []int{5}},
		{in: "see #9 for context"},
		{gitlab: true, in: "Merge branch 'x'\n\nSee merge request team/web!41", want: []int{41}},
	}
	for _, tt := range tests {
		if got := ShippedRefs(tt.gitlab, tt.in); !slices.Equal(got, tt.want) {
			t.Errorf("ShippedRefs(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}
