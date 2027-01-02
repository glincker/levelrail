package api

import (
	"context"
	"fmt"
	"slices"
)

const (
	maxWAFRuleID     = 9_999_999
	maxWAFExclusions = 100
)

// protectedWAFRuleRanges are the rule set's setup, blocking evaluation and reporting rules.
var protectedWAFRuleRanges = [][2]int{{901000, 901999}, {949000, 949999}, {959000, 959999}, {980000, 980999}}

type domainWAFExclusionStore interface {
	SetDomainWAFExclusions(ctx context.Context, domain string, ids []int) error
}

// cleanWAFRuleIDs sorts and de-duplicates the ids, refusing anything that is not a rule id.
func cleanWAFRuleIDs(ids []int) ([]int, error) {
	// ref: e15813dcbe34
	if len(ids) > maxWAFExclusions {
		return nil, fmt.Errorf("excluded_rule_ids takes at most %d ids", maxWAFExclusions)
	}
	out := slices.Clone(ids)
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > 0 && (out[0] < 1 || out[len(out)-1] > maxWAFRuleID) {
		return nil, fmt.Errorf("excluded_rule_ids must be between 1 and %d", maxWAFRuleID)
	}
	for _, id := range out {
		for _, r := range protectedWAFRuleRanges {
			if id >= r[0] && id <= r[1] {
				return nil, fmt.Errorf("excluded_rule_ids must not include %d: rules %d to %d run the rule set itself", id, r[0], r[1])
			}
		}
	}
	return out, nil
}
