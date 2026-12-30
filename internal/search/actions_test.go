package search

import (
	"slices"
	"testing"
)

func TestLexiconVerbsAreNotStopwords(t *testing.T) {
	for locale, lex := range lexicons {
		for w := range lex.Verbs {
			// "why" asks for a diagnosis but is filler to the scope parser.
			if lex.stop[w] && w != "why" {
				t.Errorf("%s: %q is both a verb and a stopword", locale, w)
			}
		}
	}
}

func TestShowHidesConfirmedActions(t *testing.T) {
	hidden := otherVerbActions(VerbShow)
	for _, a := range Actions {
		if slices.Contains(hidden, a.ID) != a.Confirm {
			t.Errorf("show %s: hidden = %v, confirm = %v", a.ID, !a.Confirm, a.Confirm)
		}
	}
}

func TestAddressAndTunnelActions(t *testing.T) {
	want := map[string]struct{ ability, href string }{
		"global.dashboard-url": {abilityRoot, "/settings/platform/addresses"},
		"global.tunnel":        {abilityRoot, "/settings/cloudflare-tunnel"},
		"global.domains":       {abilityRead, "/domains"},

		"global.free-disk":            {abilityRoot, "/storage?drawer=cleanup"},
		"global.updates":              {abilityRoot, "/update-center"},
		"global.control-plane-backup": {abilityRoot, "/settings/control-plane-backup"},
	}
	for id, w := range want {
		a, ok := actionByID[id]
		if !ok {
			t.Errorf("action %s is missing", id)
			continue
		}
		if a.Scope != ScopeGlobal || a.Ability != w.ability || a.Href != w.href {
			t.Errorf("action %s = scope %q ability %q href %q, want global %q %q", id, a.Scope, a.Ability, a.Href, w.ability, w.href)
		}
	}
}
