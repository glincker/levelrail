// Package badrelease compares the signals stored while each release of an app
// was live and names the first one that got clearly worse. It changes nothing.
package badrelease

import (
	"fmt"
	"strings"
	"time"
)

// Verdicts for one release.
const (
	VerdictGood          = "good"
	VerdictWorse         = "worse"
	VerdictNotEnoughData = "not_enough_data"
)

// Outcomes of a whole report.
const (
	StatusFound         = "found"
	StatusRecovered     = "recovered"
	StatusNoneWorse     = "none_worse"
	StatusNotEnoughData = "not_enough_data"
)

// CorrelationNote is carried by every report so no reader takes it as proof.
const CorrelationNote = "This is a correlation by time, not proof. A config, dependency, data or traffic change in the same window looks the same."

// Thresholds say how much worse counts and how much data is enough.
type Thresholds struct {
	MinWindow             time.Duration
	RatioPercent          int
	MinEvents             int
	MinDailyIncrease      int
	MinRequests           int
	MinErrorPointIncrease int
	MinLatencyIncrease    time.Duration
}

// Count is an event count over the hours it was observed.
type Count struct {
	Count   float64 `json:"count"`
	Hours   float64 `json:"hours"`
	PerHour float64 `json:"per_hour"`
}

// NewCount turns a count over a span into a rate.
func NewCount(n float64, span time.Duration) *Count {
	// ref: 83bf3c2a91ca
	c := &Count{Count: n, Hours: span.Hours()}
	if c.Hours > 0 {
		c.PerHour = n / c.Hours
	}
	return c
}

// Traffic is the request signal of one window. ErrorRate5xx is a fraction.
type Traffic struct {
	Requests     float64 `json:"requests"`
	ErrorRate5xx float64 `json:"error_rate_5xx"`
	P95Ms        float64 `json:"p95_ms"`
}

// Signals are what was stored for one window. A nil signal means no data, never zero.
type Signals struct {
	Restarts       *Count   `json:"restarts"`
	NewErrorGroups *Count   `json:"new_error_groups"`
	Traffic        *Traffic `json:"traffic"`
	CrashLoop      bool     `json:"crash_loop"`
	OOMKilled      bool     `json:"oom_killed"`
	Unhealthy      string   `json:"unhealthy,omitempty"`
	FailedDeploys  int      `json:"failed_deploys"`
}

// Release is one release and the time it was live.
type Release struct {
	DeployID      string    `json:"deploy_id"`
	Image         string    `json:"image"`
	CommitSHA     string    `json:"commit_sha,omitempty"`
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
	Live          bool      `json:"live"`
	WindowSeconds float64   `json:"window_seconds"`
	Signals       Signals   `json:"signals"`
	Verdict       string    `json:"verdict"`
	Why           []string  `json:"why"`
}

// Candidate is the earlier release judged good, to roll back to by hand.
type Candidate struct {
	DeployID  string `json:"deploy_id"`
	Image     string `json:"image"`
	CommitSHA string `json:"commit_sha,omitempty"`
}

// Report is the answer for one app, releases oldest first.
type Report struct {
	App               string     `json:"app"`
	Status            string     `json:"status"`
	Summary           string     `json:"summary"`
	FirstBadDeployID  string     `json:"first_bad_deploy_id,omitempty"`
	RollbackCandidate *Candidate `json:"rollback_candidate,omitempty"`
	Releases          []Release  `json:"releases"`
	Notes             []string   `json:"notes"`
}

// baseline pools the releases judged good so far.
type baseline struct {
	releases                    int
	restarts, restartHours      float64
	errorGroups, errorHours     float64
	requests, errors, p95Weight float64
}

func (b *baseline) add(s Signals, th Thresholds, long bool) {
	b.releases++
	if long && s.Restarts != nil {
		b.restarts += s.Restarts.Count
		b.restartHours += s.Restarts.Hours
	}
	if long && s.NewErrorGroups != nil {
		b.errorGroups += s.NewErrorGroups.Count
		b.errorHours += s.NewErrorGroups.Hours
	}
	if t := s.Traffic; t != nil && t.Requests >= float64(th.MinRequests) {
		b.requests += t.Requests
		b.errors += t.Requests * t.ErrorRate5xx
		b.p95Weight += t.Requests * t.P95Ms
	}
}

// Judge fills each release's verdict, oldest first, and picks the first bad one.
func Judge(app string, releases []Release, th Thresholds) Report {
	base := &baseline{}
	for i := range releases {
		r := &releases[i]
		r.WindowSeconds = r.To.Sub(r.From).Seconds()
		long := r.To.Sub(r.From) >= th.MinWindow
		r.Verdict, r.Why = judgeOne(r.Signals, base, th, long)
		if r.Verdict == VerdictGood {
			base.add(r.Signals, th, long)
		}
	}
	rep := Report{App: app, Releases: releases, Notes: []string{CorrelationNote}}
	conclude(&rep)
	return rep
}

func judgeOne(s Signals, base *baseline, th Thresholds, long bool) (string, []string) {
	var problems []string
	if s.CrashLoop {
		problems = append(problems, "crash loop: several restarts close together")
	}
	if s.OOMKilled {
		problems = append(problems, "a container was killed for running out of memory")
	}
	if s.Unhealthy != "" {
		return VerdictWorse, append([]string{"the post-deploy watch failed: " + s.Unhealthy}, problems...)
	}

	if base.releases == 0 {
		switch {
		case len(problems) > 0:
			return VerdictNotEnoughData, append(problems, "no earlier release judged good to compare with")
		case !long:
			return VerdictNotEnoughData, []string{shortWindow(th)}
		case s.Restarts == nil && s.NewErrorGroups == nil && s.Traffic == nil:
			return VerdictNotEnoughData, []string{"no signals stored for this window"}
		}
		return VerdictGood, []string{"starting point: nothing earlier to compare with"}
	}
	if len(problems) > 0 {
		return VerdictWorse, problems
	}
	if !long {
		return VerdictNotEnoughData, []string{shortWindow(th)}
	}

	var worse, same, missing []string
	rate := func(name string, c *Count, n, hours float64) {
		if c == nil || c.Hours <= 0 || hours <= 0 {
			missing = append(missing, name)
			return
		}
		was := n / hours
		if c.Count >= float64(th.MinEvents) && (c.PerHour-was)*24 >= float64(th.MinDailyIncrease) && ratioReached(c.PerHour, was, th) {
			worse = append(worse, fmt.Sprintf("%s: %.2f per hour, was %.2f", name, c.PerHour, was))
			return
		}
		same = append(same, name)
	}
	rate("restarts", s.Restarts, base.restarts, base.restartHours)
	rate("new error groups", s.NewErrorGroups, base.errorGroups, base.errorHours)

	if t := s.Traffic; t == nil || t.Requests < float64(th.MinRequests) || base.requests <= 0 {
		missing = append(missing, "requests")
	} else {
		wasRate, wasP95 := base.errors/base.requests, base.p95Weight/base.requests
		bad := false
		if t.Requests*t.ErrorRate5xx >= float64(th.MinEvents) && (t.ErrorRate5xx-wasRate)*100 >= float64(th.MinErrorPointIncrease) && ratioReached(t.ErrorRate5xx, wasRate, th) {
			worse = append(worse, fmt.Sprintf("5xx responses: %.1f%%, was %.1f%%", t.ErrorRate5xx*100, wasRate*100))
			bad = true
		}
		if t.P95Ms-wasP95 >= float64(th.MinLatencyIncrease.Milliseconds()) && ratioReached(t.P95Ms, wasP95, th) {
			worse = append(worse, fmt.Sprintf("p95 latency: %.0fms, was %.0fms", t.P95Ms, wasP95))
			bad = true
		}
		if !bad {
			same = append(same, "requests")
		}
	}

	if len(missing) > 0 {
		missing = []string{"no comparable data for " + strings.Join(missing, ", ")}
	}
	switch {
	case len(worse) > 0:
		return VerdictWorse, append(worse, missing...)
	case len(same) > 0:
		return VerdictGood, append([]string{"not clearly worse on " + strings.Join(same, ", ")}, missing...)
	}
	return VerdictNotEnoughData, missing
}

func ratioReached(now, was float64, th Thresholds) bool {
	return now > was && now*100 >= was*float64(th.RatioPercent)
}

func shortWindow(th Thresholds) string {
	return fmt.Sprintf("live for less than %s, too short to compare", th.MinWindow)
}

// conclude names the start of the most recent worse run and the good release before it.
func conclude(rep *Report) {
	rs := rep.Releases
	last := -1
	for i := len(rs) - 1; i >= 0; i-- {
		if rs[i].Verdict == VerdictWorse {
			last = i
			break
		}
	}
	if last < 0 {
		compared := 0
		for _, r := range rs {
			if r.Verdict == VerdictGood {
				compared++
			}
		}
		if compared < 2 || rs[len(rs)-1].Verdict != VerdictGood {
			rep.Status = StatusNotEnoughData
			rep.Summary = "Not enough data to say whether a release made the app worse."
			return
		}
		rep.Status = StatusNoneWorse
		rep.Summary = "No release is clearly worse than the ones before it."
		return
	}
	first, good := last, -1
	for i := last - 1; i >= 0; i-- {
		if rs[i].Verdict == VerdictGood {
			good = i
			break
		}
		if rs[i].Verdict == VerdictWorse {
			first = i
		}
	}
	rep.FirstBadDeployID = rs[first].DeployID
	for _, r := range rs[last+1:] {
		if r.Verdict == VerdictGood {
			rep.Status = StatusRecovered
			rep.Summary = fmt.Sprintf("It got worse at deploy %s, and a later release looks good again.", rs[first].DeployID)
			return
		}
	}
	rep.Status = StatusFound
	rep.Summary = fmt.Sprintf("It first got clearly worse at deploy %s.", rs[first].DeployID)
	if last < len(rs)-1 {
		rep.Notes = append(rep.Notes, "Releases after the worse one have too little data to say whether it is fixed.")
	}
	if good < 0 {
		rep.Notes = append(rep.Notes, "No earlier release was judged good, so there is no rollback candidate.")
		return
	}
	if first-good > 1 {
		rep.Notes = append(rep.Notes, "Releases between the rollback candidate and the first worse one have too little data, so the change may be in one of them.")
	}
	g := rs[good]
	rep.RollbackCandidate = &Candidate{DeployID: g.DeployID, Image: g.Image, CommitSHA: g.CommitSHA}
}
