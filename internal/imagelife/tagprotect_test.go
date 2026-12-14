package imagelife

import "testing"

func TestMatchTagRule(t *testing.T) {
	rules := []TagRule{
		{Scope: "global", Pattern: "prod"},
		{Scope: "global", Pattern: "v1.*"},
		{Scope: "app:web", Pattern: "stable-*"},
		{Scope: "repo:team/api", Pattern: "keep"},
	}
	cases := []struct {
		name, repo, tag string
		apps            map[string]bool
		want            string
	}{
		{"exact global", "x/y", "prod", nil, "prod"},
		{"glob global", "x/y", "v1.4.2", nil, "v1.*"},
		{"no match", "x/y", "v2.0", nil, ""},
		{"app scope owner", "x/y", "stable-3", map[string]bool{"web": true}, "stable-*"},
		{"app scope other owner", "x/y", "stable-3", map[string]bool{"db": true}, ""},
		{"repo scope", "team/api", "keep", nil, "keep"},
		{"repo scope other repo", "team/web", "keep", nil, ""},
		{"digest ref has no tag", "x/y", "", nil, ""},
	}
	for _, tc := range cases {
		r, ok := MatchTagRule(rules, tc.repo, tc.tag, tc.apps)
		if ok != (tc.want != "") || r.Pattern != tc.want {
			t.Errorf("%s: got %q %v, want %q", tc.name, r.Pattern, ok, tc.want)
		}
	}
}

func TestApplyTagRules_PlanSkipsWithReason(t *testing.T) {
	entries := []Entry{
		{ID: "a", Tags: []string{"reg.local/web:prod"}},
		{ID: "b", Tags: []string{"reg.local/web:build-7"}},
	}
	ApplyTagRules(entries, []TagRule{{Scope: ScopeGlobal, Pattern: "prod"}})
	plan := PlanGC(entries)
	if len(plan.Remove) != 1 || plan.Remove[0].ID != "b" {
		t.Fatalf("remove = %+v, want only b", plan.Remove)
	}
	if entries[0].ProtectReason != "protected by prod" {
		t.Fatalf("reason = %q", entries[0].ProtectReason)
	}
}

func TestCheckTagRule(t *testing.T) {
	for _, r := range []TagRule{{"global", ""}, {"global", "a b"}, {"bogus", "x"}, {"app:", "x"}, {"global", "[a"}} {
		if CheckTagRule(r) == nil {
			t.Errorf("%+v accepted", r)
		}
	}
	if err := CheckTagRule(TagRule{"repo:team/*", "v*"}); err != nil {
		t.Errorf("valid rule refused: %v", err)
	}
}
