package pipeline

import (
	"fmt"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// trendObs builds results from tokens "status[!]@ref:sha"; "!" marks a mixed result.
func trendObs(tokens string) []store.PipelineTestObservation {
	status := map[byte]string{'P': store.TestPassed, 'F': store.TestFailed, 'E': store.TestErrored, 'S': store.TestSkipped}
	var out []store.PipelineTestObservation
	for i, tok := range strings.Fields(tokens) {
		head, where, _ := strings.Cut(tok, "@")
		ref, sha, _ := strings.Cut(where, ":")
		if ref == "" {
			ref = "main"
		}
		out = append(out, store.PipelineTestObservation{RunID: fmt.Sprintf("r%d", i+1), RunNumber: i + 1, Ref: ref, CommitSHA: sha,
			Status: status[head[0]], Mixed: strings.HasSuffix(head, "!")})
	}
	return out
}

func TestAnalyzeTest(t *testing.T) {
	cases := []struct {
		name    string
		results string
		latest  int
		ref     string
		flaky   string
		flips   int
		newFail bool
	}{
		{name: "empty", results: ""},
		{name: "steady pass", results: "P P P", latest: 3},
		{name: "regression", results: "P P F", latest: 3, flips: 1, newFail: true},
		{name: "error counts as fail", results: "P E", latest: 2, flips: 1, newFail: true},
		{name: "still failing is not new", results: "P F F", latest: 3, flips: 1},
		{name: "never passed", results: "F F", latest: 2},
		{name: "first result failing", results: "F", latest: 1},
		{name: "skip is looked through", results: "P S F", latest: 3, flips: 1, newFail: true},
		{name: "skipped latest", results: "P S", latest: 2},
		{name: "absent from latest run", results: "P F", latest: 3, flips: 1},
		{name: "break and fix is not flaky", results: "P F P", latest: 3, flips: 2},
		{name: "repeated flips", results: "P F P F", latest: 4, flips: 3, flaky: "3 times", newFail: true},
		{name: "same commit", results: "P@main:abc F@main:abc", latest: 2, flips: 1, flaky: "commit abc", newFail: true},
		{name: "same commit across refs", results: "F@pr:abc P@main:abc", latest: 2, ref: "main", flaky: "commit abc"},
		{name: "skip on same commit", results: "P@main:abc S@main:abc"},
		{name: "empty commit never matches", results: "P F", flips: 1},
		{name: "mixed run", results: "P P!", latest: 2, flaky: "within one run"},
		{name: "mixed failure is not new", results: "P F!", latest: 2, flips: 1, flaky: "within one run"},
		{name: "other ref is no baseline", results: "P@main F@pr", latest: 2, ref: "pr"},
		{name: "baseline skips other refs", results: "P@main F@pr F@main", latest: 3, flips: 1, newFail: true},
		{name: "flips are per ref", results: "P@a F@b P@a F@b P@a F@b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var latest *store.PipelineTestRun
			if c.latest > 0 {
				ref := c.ref
				if ref == "" {
					ref = "main"
				}
				latest = &store.PipelineTestRun{ID: fmt.Sprintf("r%d", c.latest), Number: c.latest, Ref: ref}
			}
			got := AnalyzeTest(trendObs(c.results), latest, 3)
			if got.Flaky != (c.flaky != "") || !strings.Contains(got.FlakyReason, c.flaky) {
				t.Errorf("flaky = %v %q, want %q", got.Flaky, got.FlakyReason, c.flaky)
			}
			if got.Flips != c.flips || got.NewlyFailing != c.newFail || (got.LastPass != nil) != c.newFail {
				t.Errorf("flips = %d newly failing = %v last pass = %v", got.Flips, got.NewlyFailing, got.LastPass)
			}
		})
	}
}
