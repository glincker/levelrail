package pipeline

import (
	"sort"
	"strings"
)

// Job outcomes the insight functions understand, matching store statuses.
const (
	sampleOK     = "succeeded"
	sampleFailed = "failed"
)

// JobSample is one job's outcome in one run. Key may carry a matrix suffix.
type JobSample struct {
	Key             string
	Status          string
	DurationSeconds int64
	Attempt         int
	Steps           []StepSample
}

// StepSample is one step's outcome inside a job run.
type StepSample struct {
	Name            string
	Status          string
	DurationSeconds int64
	Attempt         int
}

// RunSample is one finished run, as handed to Insights newest first.
type RunSample struct {
	RunID     string
	Number    int
	CommitSHA string
	Status    string
	// DurationSeconds is the whole run's wall time, 0 when unknown.
	DurationSeconds int64
	Jobs            []JobSample
}

// JobInsight summarises one job over a window of runs.
type JobInsight struct {
	Job         string  `json:"job"`
	Runs        int     `json:"runs"`
	Failures    int     `json:"failures"`
	FailureRate float64 `json:"failure_rate"`
	P50Seconds  int64   `json:"p50_seconds"`
	LastSeconds int64   `json:"last_seconds"`
	Flaky       bool    `json:"flaky"`
	FlakyReason string  `json:"flaky_reason,omitempty"`
}

// JobDelta is how a job's duration moved between two runs.
type JobDelta struct {
	Job             string  `json:"job"`
	BaselineSeconds int64   `json:"baseline_seconds"`
	CurrentSeconds  int64   `json:"current_seconds"`
	DeltaSeconds    int64   `json:"delta_seconds"`
	DeltaPercent    float64 `json:"delta_percent"`
}

// StepInsight is JobInsight for one step, keyed "job/step".
type StepInsight struct {
	Job         string  `json:"job"`
	Step        string  `json:"step"`
	Runs        int     `json:"runs"`
	Failures    int     `json:"failures"`
	FailureRate float64 `json:"failure_rate"`
	P50Seconds  int64   `json:"p50_seconds"`
	Flaky       bool    `json:"flaky"`
	FlakyReason string  `json:"flaky_reason,omitempty"`
}

// RunPoint is one run on the duration trend.
type RunPoint struct {
	RunID           string `json:"run_id"`
	Number          int    `json:"number"`
	Status          string `json:"status"`
	DurationSeconds int64  `json:"duration_seconds"`
	// ComputeSeconds sums the run's job times; CostMicros prices it when a rate is set.
	ComputeSeconds int64 `json:"compute_seconds"`
	CostMicros     int64 `json:"cost_micros,omitempty"`
}

// Insights is the run-over-run view of a pipeline.
type Insights struct {
	Window int          `json:"window"`
	Jobs   []JobInsight `json:"jobs"`
	// Steps lists steps with at least one failure or a flaky flag.
	Steps []StepInsight `json:"steps"`
	// Trend is the run duration series, oldest first.
	Trend []RunPoint `json:"trend"`
	// TrendPercent is the newest run against the median of the earlier
	// succeeded runs, 0 when there is no baseline.
	TrendPercent float64 `json:"trend_percent"`
	// RateMicros is the price per compute minute in millionths, 0 when cost is off.
	RateMicros int64 `json:"rate_micros,omitempty"`
	// CostMicros is the estimated cost of the runs in the window.
	CostMicros int64      `json:"cost_micros,omitempty"`
	DiffRunID  string     `json:"diff_run_id,omitempty"`
	DiffBaseID string     `json:"diff_base_run_id,omitempty"`
	Diff       []JobDelta `json:"diff"`
}

func baseKey(k string) string {
	if i := strings.IndexByte(k, '['); i >= 0 {
		return k[:i]
	}
	return k
}

// jobTotals sums matrix instances so a job is one number per run.
func jobTotals(r RunSample) map[string]JobSample {
	out := map[string]JobSample{}
	for _, j := range r.Jobs {
		if j.Status != sampleOK && j.Status != sampleFailed {
			continue
		}
		k := baseKey(j.Key)
		cur, seen := out[k]
		if !seen {
			out[k] = JobSample{Key: k, Status: j.Status, DurationSeconds: j.DurationSeconds, Attempt: j.Attempt}
			continue
		}
		if j.Status == sampleFailed {
			cur.Status = sampleFailed
		}
		if j.DurationSeconds > cur.DurationSeconds {
			cur.DurationSeconds = j.DurationSeconds
		}
		if j.Attempt > cur.Attempt {
			cur.Attempt = j.Attempt
		}
		out[k] = cur
	}
	return out
}

func median(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	c := append([]int64(nil), v...)
	sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
	return c[len(c)/2]
}

// flaky flags a job whose result changes without the code changing: both
// outcomes on one commit, success only after a retry, or frequent flips at a
// failure rate that is neither rare nor constant.
func flaky(results []string, sameCommitMixed, retriedOK bool) (bool, string) {
	if sameCommitMixed {
		return true, "passed and failed on the same commit"
	}
	if retriedOK {
		return true, "passed only after a retry"
	}
	flips := 0
	for i := 1; i < len(results); i++ {
		if results[i] != results[i-1] {
			flips++
		}
	}
	fails := 0
	for _, r := range results {
		if r == sampleFailed {
			fails++
		}
	}
	if len(results) >= 6 && flips >= 3 && fails*10 >= len(results) && fails*10 <= len(results)*9 {
		return true, "result flips between runs"
	}
	return false, ""
}

// ComputeInsights builds per-job stats and flaky flags over runs (newest
// first), plus a duration diff of the newest run against the latest earlier
// run in which every shared job succeeded.
func ComputeInsights(runs []RunSample) Insights {
	res := Insights{Window: len(runs), Jobs: []JobInsight{}, Steps: []StepInsight{}, Trend: []RunPoint{}, Diff: []JobDelta{}}
	res.Steps = stepInsights(runs)
	res.Trend, res.TrendPercent = durationTrend(runs)
	type acc struct {
		durs       []int64
		results    []string
		last       int64
		byCommit   map[string]map[string]bool
		retriedOK  bool
		failures   int
		seenLatest bool
	}
	accs := map[string]*acc{}
	var order []string
	for _, r := range runs {
		for k, j := range jobTotals(r) {
			a := accs[k]
			if a == nil {
				a = &acc{byCommit: map[string]map[string]bool{}}
				accs[k] = a
				order = append(order, k)
			}
			if !a.seenLatest {
				a.last, a.seenLatest = j.DurationSeconds, true
			}
			a.results = append(a.results, j.Status)
			if j.Status == sampleOK {
				a.durs = append(a.durs, j.DurationSeconds)
				if j.Attempt > 1 {
					a.retriedOK = true
				}
			} else {
				a.failures++
			}
			if r.CommitSHA != "" {
				if a.byCommit[r.CommitSHA] == nil {
					a.byCommit[r.CommitSHA] = map[string]bool{}
				}
				a.byCommit[r.CommitSHA][j.Status] = true
			}
		}
	}
	sort.Strings(order)
	for _, k := range order {
		a := accs[k]
		mixed := false
		for _, st := range a.byCommit {
			if st[sampleOK] && st[sampleFailed] {
				mixed = true
			}
		}
		n := len(a.results)
		fl, why := flaky(a.results, mixed, a.retriedOK)
		res.Jobs = append(res.Jobs, JobInsight{
			Job: k, Runs: n, Failures: a.failures, FailureRate: float64(a.failures) / float64(n),
			P50Seconds: median(a.durs), LastSeconds: a.last, Flaky: fl, FlakyReason: why,
		})
	}
	if len(runs) < 2 {
		return res
	}
	cur := jobTotals(runs[0])
	for _, base := range runs[1:] {
		bt := jobTotals(base)
		ok := len(bt) > 0
		for _, j := range bt {
			if j.Status != sampleOK {
				ok = false
			}
		}
		if !ok {
			continue
		}
		res.DiffRunID, res.DiffBaseID = runs[0].RunID, base.RunID
		keys := make([]string, 0, len(cur))
		for k := range cur {
			if _, shared := bt[k]; shared {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			d := JobDelta{Job: k, BaselineSeconds: bt[k].DurationSeconds, CurrentSeconds: cur[k].DurationSeconds}
			d.DeltaSeconds = d.CurrentSeconds - d.BaselineSeconds
			if d.BaselineSeconds > 0 {
				d.DeltaPercent = float64(d.DeltaSeconds) * 100 / float64(d.BaselineSeconds)
			}
			res.Diff = append(res.Diff, d)
		}
		break
	}
	return res
}

// durationTrend returns the run durations oldest first and how far the
// newest run sits from the median of earlier succeeded runs.
func durationTrend(runs []RunSample) ([]RunPoint, float64) {
	pts := make([]RunPoint, 0, len(runs))
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		pts = append(pts, RunPoint{RunID: r.RunID, Number: r.Number, Status: r.Status, DurationSeconds: r.DurationSeconds, ComputeSeconds: ComputeSeconds(r.Jobs)})
	}
	if len(runs) < 2 || runs[0].DurationSeconds <= 0 {
		return pts, 0
	}
	var base []int64
	for _, r := range runs[1:] {
		if r.Status == sampleOK && r.DurationSeconds > 0 {
			base = append(base, r.DurationSeconds)
		}
	}
	m := median(base)
	if m == 0 {
		return pts, 0
	}
	return pts, float64(runs[0].DurationSeconds-m) * 100 / float64(m)
}

// stepInsights applies the job flaky rules to each step across runs and
// keeps only steps that failed or look flaky.
func stepInsights(runs []RunSample) []StepInsight {
	type acc struct {
		job, step string
		durs      []int64
		results   []string
		byCommit  map[string]map[string]bool
		retriedOK bool
		failures  int
	}
	accs := map[string]*acc{}
	var order []string
	for _, r := range runs {
		for _, j := range r.Jobs {
			for _, st := range j.Steps {
				if st.Status != sampleOK && st.Status != sampleFailed {
					continue
				}
				k := baseKey(j.Key) + "/" + st.Name
				a := accs[k]
				if a == nil {
					a = &acc{job: baseKey(j.Key), step: st.Name, byCommit: map[string]map[string]bool{}}
					accs[k] = a
					order = append(order, k)
				}
				a.results = append(a.results, st.Status)
				if st.Status == sampleOK {
					a.durs = append(a.durs, st.DurationSeconds)
					if st.Attempt > 1 {
						a.retriedOK = true
					}
				} else {
					a.failures++
				}
				if r.CommitSHA != "" {
					if a.byCommit[r.CommitSHA] == nil {
						a.byCommit[r.CommitSHA] = map[string]bool{}
					}
					a.byCommit[r.CommitSHA][st.Status] = true
				}
			}
		}
	}
	sort.Strings(order)
	out := []StepInsight{}
	for _, k := range order {
		a := accs[k]
		mixed := false
		for _, m := range a.byCommit {
			if m[sampleOK] && m[sampleFailed] {
				mixed = true
			}
		}
		fl, why := flaky(a.results, mixed, a.retriedOK)
		if a.failures == 0 && !fl {
			continue
		}
		n := len(a.results)
		out = append(out, StepInsight{
			Job: a.job, Step: a.step, Runs: n, Failures: a.failures,
			FailureRate: float64(a.failures) / float64(n), P50Seconds: median(a.durs),
			Flaky: fl, FlakyReason: why,
		})
	}
	return out
}
