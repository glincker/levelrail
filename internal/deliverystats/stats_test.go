package deliverystats

import (
	"testing"
	"time"
)

func TestCompute(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return base.Add(time.Duration(h) * time.Hour) }
	opts := Options{Since: base, Until: base.Add(10 * 24 * time.Hour), MinSamples: 1}
	val := func(v float64) *float64 { return &v }
	ok := func(h int) Attempt { return Attempt{App: "a", Succeeded: true, FinishedAt: at(h)} }
	bad := func(h int) Attempt { return Attempt{App: "a", FinishedAt: at(h)} }
	back := func(h int) Attempt { return Attempt{App: "a", Succeeded: true, Rollback: true, FinishedAt: at(h)} }
	lead := ok(5)
	lead.CommitSHA, lead.CommitAt = "c1", at(3)
	again := lead
	again.FinishedAt = at(40)

	tests := []struct {
		name                     string
		in                       []Attempt
		min                      int
		freq, lead, cfr, restore *float64
		restoreWhy               string
	}{
		{name: "empty is unknown, not zero", restoreWhy: UnknownNoDeploys},
		{name: "outside window ignored", in: []Attempt{ok(-5)}, restoreWhy: UnknownNoDeploys},
		{name: "no commit time", in: []Attempt{ok(1)}, freq: val(0.1), cfr: val(0), restoreWhy: UnknownNoFailures},
		{name: "same commit counted once", in: []Attempt{lead, again}, freq: val(0.2), lead: val(7200), cfr: val(0), restoreWhy: UnknownNoFailures},
		{name: "failure then fix", in: []Attempt{bad(1), bad(2), ok(4)}, freq: val(0.1), cfr: val(2.0 / 3), restore: val(10800)},
		{name: "rollback fails the change", in: []Attempt{ok(1), back(3)}, freq: val(0.1), cfr: val(1), restore: val(7200)},
		{name: "still broken", in: []Attempt{bad(1)}, freq: val(0), cfr: val(1), restoreWhy: UnknownNotRestored},
		{name: "few samples", in: []Attempt{bad(1), ok(2)}, min: 3, freq: val(0.1), restoreWhy: UnknownFewSamples},
	}
	same := func(a, b *float64) bool {
		if a == nil || b == nil {
			return a == b
		}
		return *a-*b < 1e-9 && *b-*a < 1e-9
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := opts
			if tc.min > 0 {
				o.MinSamples = tc.min
			}
			r := Compute(tc.in, o)
			for _, c := range []struct {
				name string
				got  Metric
				want *float64
			}{{"frequency", r.DeployFrequency, tc.freq}, {"lead", r.LeadTime, tc.lead}, {"cfr", r.ChangeFailureRate, tc.cfr}, {"restore", r.TimeToRestore, tc.restore}} {
				if !same(c.got.Value, c.want) {
					t.Errorf("%s = %+v, want %v", c.name, c.got, c.want)
				}
				if c.got.Value == nil && c.got.Unknown == "" {
					t.Errorf("%s has no value and no reason", c.name)
				}
			}
			if r.TimeToRestore.Unknown != tc.restoreWhy {
				t.Errorf("restore reason = %q, want %q", r.TimeToRestore.Unknown, tc.restoreWhy)
			}
		})
	}
}

func TestRollbackAfterFailedDeployCountsOneFailure(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	got := Compute([]Attempt{
		{App: "a", Succeeded: true, FinishedAt: base},
		{App: "a", FinishedAt: base.Add(time.Hour)},
		{App: "a", Succeeded: true, Rollback: true, FinishedAt: base.Add(time.Hour + time.Minute)},
	}, Options{Since: base.Add(-time.Hour), Until: base.Add(48 * time.Hour), MinSamples: 1})
	if got.FailedChanges != 1 || got.ChangeFailureRate.Value == nil || *got.ChangeFailureRate.Value != 0.5 {
		t.Fatalf("failure rate: %+v", got)
	}
	if got.TimeToRestore.Value == nil || *got.TimeToRestore.Value != 60 {
		t.Fatalf("restore time: %+v", got.TimeToRestore)
	}
}
