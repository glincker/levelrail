package connhub

import (
	"slices"
	"strings"
)

// WarnFullAccountKey marks a key that reaches far more than one bucket.
const WarnFullAccountKey = "full_account_key"

// Reusable is one candidate that can be bound as is, with what a picker shows.
type Reusable struct {
	Candidate
	Label       string   `json:"label"`
	Health      string   `json:"health"`
	BoundCount  int      `json:"bound_count"`
	Warnings    []string `json:"warnings"`
	Preselected bool     `json:"preselected"`
}

// ReuseList is the reuse-only answer for one consumer.
type ReuseList struct {
	Mode       string     `json:"mode"`
	Candidates []Reusable `json:"candidates"`
	DeepLink   string     `json:"deep_link,omitempty"`
}

// ReusableFor narrows Compatible to keys usable without minting a new one,
// sorted narrowest scope, healthiest, then most recently verified.
func ReusableFor(consumer Consumer, conns []Connection, target Target, granted func(Connection) bool) ReuseList {
	// ref: b8ddc18a113c
	m := Compatible(consumer, conns, target, granted)
	out := ReuseList{Mode: m.Mode, DeepLink: m.DeepLink, Candidates: []Reusable{}}
	if out.Mode == ReuseDerive {
		out.Mode = ReuseBackupOnly
	}
	byRef := make(map[string]Connection, len(conns))
	for _, c := range conns {
		byRef[c.Ref] = c
	}
	found := map[string]bool{}
	for _, c := range m.Candidates {
		found[c.Ref] = true
	}
	for _, c := range m.Candidates {
		// The default cloud account and the node provider row hold one secret.
		if c.NeedsDerive || (c.Kind == KindNodeProvider && found[KindCloudAccount+":"+c.Provider+"-default"]) {
			continue
		}
		src := byRef[c.Ref]
		r := Reusable{Candidate: c, Label: src.Label, Health: src.Health, BoundCount: src.BoundCount, Warnings: []string{}}
		if c.FullAccountKey {
			r.Warnings = append(r.Warnings, WarnFullAccountKey)
		}
		out.Candidates = append(out.Candidates, r)
	}
	slices.SortStableFunc(out.Candidates, compareReusable)
	if len(out.Candidates) == 1 && !out.Candidates[0].FullAccountKey && !needsAttention(out.Candidates[0].Health) {
		out.Candidates[0].Preselected = true
	}
	return out
}

// needsAttention marks a key that would fail when used, so a picker never defaults to it.
func needsAttention(health string) bool {
	return health == HealthExpired || health == HealthNeedsReconnect
}

func compareReusable(a, b Reusable) int {
	if d := scopeRank(a.Scope) - scopeRank(b.Scope); d != 0 {
		return d
	}
	if d := healthRank(a.Health) - healthRank(b.Health); d != 0 {
		return d
	}
	switch {
	case a.LastVerified != nil && b.LastVerified != nil:
		if d := b.LastVerified.Compare(*a.LastVerified); d != 0 {
			return d
		}
	case a.LastVerified != nil:
		return -1
	case b.LastVerified != nil:
		return 1
	}
	return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
}

func scopeRank(scope string) int {
	switch scope {
	case "app":
		return 0
	case "org":
		return 1
	}
	return 2
}

func healthRank(health string) int {
	switch health {
	case HealthOK:
		return 0
	case HealthUnknown, "":
		return 1
	}
	return 2
}
