package rehearsal

import (
	"context"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/reqinspect"
)

type fakeReplayer map[string]reqinspect.ReplayResult

func (f fakeReplayer) ReplaySafe(_ context.Context, rec *reqinspect.Record, target reqinspect.SafeTarget, _ func(string) string, _ ...string) (reqinspect.ReplayResult, error) {
	return f[target.Owner+" "+rec.Path], nil
}

func TestDoVerdictAndCounts(t *testing.T) {
	ok := func(body string) reqinspect.ReplayResult {
		return reqinspect.ReplayResult{Status: 200, DurationMs: 5, Body: body}
	}
	denied := reqinspect.ReplayResult{Status: 401}
	tests := []struct {
		name     string
		old, new reqinspect.ReplayResult
		want     Verdict
	}{
		{"same shape other values", ok(`{"a":1}`), ok(`{"a":2}`), VerdictSame},
		{"ignored key", ok(`{"a":1}`), ok(`{"a":1,"trace":"x"}`), VerdictSame},
		{"removed key", ok(`{"a":1}`), ok(`{}`), VerdictDifferent},
		{"status", ok(""), reqinspect.ReplayResult{Status: 500}, VerdictDifferent},
		{"both refused", denied, denied, VerdictInconclusive},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rep := Do(context.Background(), fakeReplayer{"old /x": tc.old, "new /x": tc.new}, Run{
				Records: []*reqinspect.Record{{Method: "GET", Path: "/x"}, {Method: "POST", Path: "/x"}},
				Old:     reqinspect.SafeTarget{Owner: "old"},
				New:     reqinspect.SafeTarget{Owner: "new"},
			}, Options{MaxRequests: 5, IgnoreKeys: []string{"trace"}, SlowPercent: 200})
			if rep.Verdict != tc.want || rep.Counts.Captured != 2 || rep.Counts.Eligible != 1 || rep.Counts.Replayed != 1 {
				t.Fatalf("verdict %s counts %+v", rep.Verdict, rep.Counts)
			}
		})
	}
}

func TestSelectDedupesIgnoringCredentialQuery(t *testing.T) {
	got, eligible := Select([]*reqinspect.Record{
		{Method: "GET", Path: "/a", RawQuery: "token=1"},
		{Method: "GET", Path: "/a", RawQuery: "token=2"},
		{Method: "DELETE", Path: "/a"},
	}, 10)
	if len(got) != 1 || eligible != 2 {
		t.Fatalf("selected %d eligible %d", len(got), eligible)
	}
}

func TestIgnoredMatchesPathsAndNames(t *testing.T) {
	ignore := []string{"$.meta", "ts"}
	got := shape(`{"meta":{"a":1},"metadata":1,"items":[{"ts":1}]}`, ignore)
	want := []string{"$.items:array", "$.items[]:object", "$.metadata:number", "$:object"}
	if !slices.Equal(got, want) {
		t.Fatalf("shape %v", got)
	}
}
