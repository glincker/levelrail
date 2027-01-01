package api

import (
	"slices"
	"testing"
)

func TestCleanWAFRuleIDs(t *testing.T) {
	got, err := cleanWAFRuleIDs([]int{942100, 920350, 942100})
	if err != nil || !slices.Equal(got, []int{920350, 942100}) {
		t.Errorf("got %v err %v", got, err)
	}
	for _, bad := range [][]int{{0}, {-1}, {maxWAFRuleID + 1}, make([]int, maxWAFExclusions+1)} {
		if _, err := cleanWAFRuleIDs(bad); err == nil {
			t.Errorf("%d ids starting %d accepted", len(bad), bad[0])
		}
	}
}

func TestCleanWAFRuleIDs_RefusesRuleSetMachinery(t *testing.T) {
	for _, id := range []int{901000, 901999, 949110, 959100, 980170, 980999} {
		if _, err := cleanWAFRuleIDs([]int{942100, id}); err == nil {
			t.Errorf("rule %d accepted", id)
		}
	}
	if _, err := cleanWAFRuleIDs([]int{900999, 902000, 948999, 950000, 958999, 960000, 979999, 981000}); err != nil {
		t.Errorf("neighbouring rules refused: %v", err)
	}
}
