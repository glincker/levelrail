package core

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/diagnose"
)

func TestDiagnoseCommunityMatchesRules(t *testing.T) {
	Reset()
	in := diagnose.Input{
		ServiceName:    "web",
		Attempt:        &diagnose.AttemptInput{Status: "failed", Error: "pull access denied for repo"},
		RecentLogLines: []string{"bind: address already in use"},
		Facts:          diagnose.Facts{Port: 3000, ListeningPorts: []int{8080}},
	}
	want := diagnose.Diagnose(in)
	got := Diagnose(context.Background(), in)
	if got.Explanation != want.Explanation || got.Suggestion != want.Suggestion || got.Confidence != want.Confidence {
		t.Fatalf("summary mismatch: got %+v want %+v", got, want)
	}
	if len(got.Causes) != len(want.Causes) || len(got.MatchedSignals) != len(want.MatchedSignals) {
		t.Fatalf("detail mismatch: got %d/%d want %d/%d", len(got.Causes), len(got.MatchedSignals), len(want.Causes), len(want.MatchedSignals))
	}
	for i, c := range want.Causes {
		if got.Causes[i].Code != c.Code || len(got.Causes[i].Fixes) != len(c.Fixes) {
			t.Fatalf("cause %d mismatch", i)
		}
	}
}
