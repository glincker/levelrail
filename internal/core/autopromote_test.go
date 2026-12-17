package core

import "testing"

func TestAutoPromoteDecider(t *testing.T) {
	ready := AutoPromoteFacts{Release: "r1", Healthy: true, Allowed: true}
	with := func(edit func(*AutoPromoteFacts)) AutoPromoteFacts {
		f := ready
		edit(&f)
		return f
	}
	cases := []struct {
		name           string
		facts          AutoPromoteFacts
		action, reason string
	}{
		{"ready", ready, AutoPromoteDeploy, ""},
		{"protected target", with(func(f *AutoPromoteFacts) { f.TargetProtected = true }), AutoPromoteHold, ""},
		{"mutable tag only", with(func(f *AutoPromoteFacts) { f.Unpinned = true }), AutoPromoteWait, AutoPromoteWaitNoDigest},
		{"same release", with(func(f *AutoPromoteFacts) { f.AlreadyPromoted = true }), AutoPromoteWait, AutoPromoteWaitDone},
		{"soaking", with(func(f *AutoPromoteFacts) { f.RemainingSeconds = 5 }), AutoPromoteWait, AutoPromoteWaitSoaking},
		{"unhealthy", with(func(f *AutoPromoteFacts) { f.Healthy = false }), AutoPromoteWait, AutoPromoteWaitUnhealthy},
		{"lost access", with(func(f *AutoPromoteFacts) { f.Allowed = false }), AutoPromoteWait, AutoPromoteWaitNoApprover},
		{"frozen protected", with(func(f *AutoPromoteFacts) { f.Frozen, f.TargetProtected = true, true }), AutoPromoteWait, AutoPromoteWaitFrozen},
	}
	for _, c := range cases {
		if got := JudgeAutoPromote(c.facts); got.Action != c.action || got.Reason != c.reason {
			t.Errorf("%s: got %+v, want %s %s", c.name, got, c.action, c.reason)
		}
	}
}
