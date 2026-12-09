package badrelease

import (
	"testing"
	"time"
)

var testThresholds = Thresholds{
	MinWindow: 30 * time.Minute, RatioPercent: 200, MinEvents: 3, MinDailyIncrease: 2,
	MinRequests: 100, MinErrorPointIncrease: 2, MinLatencyIncrease: 200 * time.Millisecond,
}

func rel(id string, hours float64, s Signals) Release {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return Release{DeployID: id, Image: "img:" + id, From: from, To: from.Add(time.Duration(hours * float64(time.Hour))), Signals: s}
}

func quiet(hours float64) Signals {
	span := time.Duration(hours * float64(time.Hour))
	return Signals{Restarts: NewCount(0, span), Traffic: &Traffic{Requests: 1000, ErrorRate5xx: 0.001, P95Ms: 100}}
}

func TestJudge(t *testing.T) {
	noisy := Signals{Restarts: NewCount(0, 10*time.Hour), Traffic: &Traffic{Requests: 1000, ErrorRate5xx: 0.2, P95Ms: 100}}
	cases := []struct {
		name      string
		releases  []Release
		status    string
		firstBad  string
		candidate string
	}{
		{"5xx jump", []Release{rel("a", 10, quiet(10)), rel("b", 10, noisy), rel("c", 10, noisy)}, StatusFound, "b", "a"},
		{"gap before bad", []Release{rel("a", 10, quiet(10)), rel("b", 0.1, quiet(0.1)), rel("c", 10, noisy)}, StatusFound, "c", "a"},
		{"recovered", []Release{rel("a", 10, quiet(10)), rel("b", 10, noisy), rel("c", 10, quiet(10))}, StatusRecovered, "b", ""},
		{"steady", []Release{rel("a", 10, quiet(10)), rel("b", 10, quiet(10))}, StatusNoneWorse, "", ""},
		{"expired is not zero", []Release{rel("a", 10, Signals{}), rel("b", 10, Signals{})}, StatusNotEnoughData, "", ""},
		{"one release", []Release{rel("a", 10, quiet(10))}, StatusNotEnoughData, "", ""},
		{"short crash loop", []Release{rel("a", 10, quiet(10)), rel("b", 0.1, Signals{CrashLoop: true})}, StatusFound, "b", "a"},
		{"restart rate not count", []Release{
			rel("a", 100, Signals{Restarts: NewCount(10, 100*time.Hour)}),
			rel("b", 1, Signals{Restarts: NewCount(5, time.Hour)}),
		}, StatusFound, "b", "a"},
		{"nothing before", []Release{rel("a", 10, Signals{OOMKilled: true})}, StatusNotEnoughData, "", ""},
		{"no releases", nil, StatusNotEnoughData, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Judge("web", tc.releases, testThresholds)
			candidate := ""
			if got.RollbackCandidate != nil {
				candidate = got.RollbackCandidate.DeployID
			}
			if got.Status != tc.status || got.FirstBadDeployID != tc.firstBad || candidate != tc.candidate {
				t.Errorf("status=%s first=%s candidate=%s, want %s %s %s: %+v", got.Status, got.FirstBadDeployID, candidate, tc.status, tc.firstBad, tc.candidate, got.Releases)
			}
		})
	}
}
