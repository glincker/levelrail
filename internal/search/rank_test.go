package search

import (
	"testing"
	"time"
)

func TestTitleTier(t *testing.T) {
	for _, tc := range []struct {
		title string
		terms []string
		want  tier
	}{
		{"API", []string{"api"}, tierExact},
		{"old-data", []string{"old", "data"}, tierExact},
		{"api-gateway", []string{"api"}, tierPrefix},
		{"secret-api", []string{"api"}, tierWords},
		{"rapid", []string{"api"}, tierText},
		{"web", []string{"nginx"}, tierText},
		{"anything", nil, tierText},
	} {
		if got := titleTier(tc.title, tc.terms); got != tc.want {
			t.Errorf("titleTier(%q, %v) = %d, want %d", tc.title, tc.terms, got, tc.want)
		}
	}
}

func TestTypoableSkipsShortAndCJK(t *testing.T) {
	for term, want := range map[string]bool{"api": false, "blog": true, "ブログ記事": false} {
		if got := typoable(term); got != want {
			t.Errorf("typoable(%q) = %v", term, got)
		}
	}
}

func TestUsageNeverCrossesTiersAndDecays(t *testing.T) {
	now, w := time.Now(), DefaultWeights()
	app := candidate{doc: Doc{Kind: KindApp}, relevance: 20}
	doc := candidate{doc: Doc{Kind: KindDoc}, relevance: 0.01}
	fresh, old := usage{uses: 50, lastUsed: now}, usage{uses: 50, lastUsed: now.Add(-60 * 24 * time.Hour)}
	if score(app, tierPrefix, fresh, w, now) >= score(doc, tierExact, usage{}, w, now) {
		t.Error("a well used prefix match beat an exact one")
	}
	never := score(app, tierWords, usage{}, w, now)
	if a, b := score(app, tierWords, fresh, w, now), score(app, tierWords, old, w, now); a <= b || b <= never {
		t.Errorf("fresh %f, old %f, never %f must fall in that order", a, b, never)
	}
}

func TestDeploymentsPageKeepsTimeWindow(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	got := deploymentsPage(Parse("failed deploys yesterday", now, time.UTC, "en"), nil)
	want := "/deployments?since=2026-03-09T00%3A00%3A00Z&status=failed&until=2026-03-10T00%3A00%3A00Z"
	if got == nil || got.Href != want {
		t.Fatalf("page = %+v, want %s", got, want)
	}
}
