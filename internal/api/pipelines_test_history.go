package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type pipelineTestHistoryStore interface {
	ScanPipelineTestHistory(ctx context.Context, pipelineID string, f store.PipelineTestFilter, fn func(store.PipelineTest, []store.PipelineTestObservation)) (bool, error)
	LatestPipelineTestRun(ctx context.Context, pipelineID, ref string) (store.PipelineTestRun, error)
	GetPipelineTest(ctx context.Context, pipelineID string, id int64) (store.PipelineTest, error)
	ListActivePipelineTestMutes(ctx context.Context, pipelineID string, now time.Time) ([]store.PipelineTestMute, error)
	SavePipelineTestMute(ctx context.Context, m store.PipelineTestMute) (store.PipelineTestMute, error)
	DeletePipelineTestMute(ctx context.Context, pipelineID string, id int64) (store.PipelineTestMute, error)
}

const (
	testListAll         = "all"
	testListFlaky       = "flaky"
	testListNewFailures = "new_failures"

	testPageDefault = 50
	testPageMax     = 200
)

type pipelineTestRunRef struct {
	ID        string `json:"id"`
	Number    int    `json:"number"`
	Ref       string `json:"ref"`
	CommitSHA string `json:"commit_sha"`
}

type pipelineTestSummary struct {
	ID             int64     `json:"id"`
	Job            string    `json:"job"`
	Suite          string    `json:"suite,omitempty"`
	Class          string    `json:"class,omitempty"`
	Name           string    `json:"name"`
	Runs           int       `json:"runs"`
	Passed         int       `json:"passed"`
	Failed         int       `json:"failed"`
	Skipped        int       `json:"skipped"`
	LastStatus     string    `json:"last_status"`
	LastRunID      string    `json:"last_run_id"`
	LastRunNumber  int       `json:"last_run_number"`
	LastRunAt      time.Time `json:"last_run_at"`
	AvgDurationMS  int64     `json:"avg_duration_ms"`
	Flips          int       `json:"flips"`
	Flaky          bool      `json:"flaky"`
	FlakyReason    string    `json:"flaky_reason,omitempty"`
	NewlyFailing   bool      `json:"newly_failing"`
	LastPassNumber int       `json:"last_pass_run_number,omitempty"`
	LastPassSHA    string    `json:"last_pass_commit_sha,omitempty"`
	// Mute is set while the test's failures do not fail its job.
	Mute *pipelineTestMute `json:"mute,omitempty"`
}

type pipelineTestPage struct {
	// LatestRun is the run newly failing tests are judged against; absent without results.
	LatestRun *pipelineTestRunRef   `json:"latest_run,omitempty"`
	Total     int                   `json:"total"`
	Limit     int                   `json:"limit"`
	Offset    int                   `json:"offset"`
	Tests     []pipelineTestSummary `json:"tests"`
	// Truncated means only the newest results were read.
	Truncated bool `json:"truncated,omitempty"`
	// Mutes lists every live mute, including tests whose history is gone.
	Mutes       []pipelineTestMute `json:"mutes"`
	MuteMaxDays int                `json:"mute_max_days"`
}

type pipelineTestResult struct {
	RunID      string    `json:"run_id"`
	RunNumber  int       `json:"run_number"`
	Ref        string    `json:"ref"`
	CommitSHA  string    `json:"commit_sha"`
	Status     string    `json:"status"`
	Mixed      bool      `json:"mixed,omitempty"`
	DurationMS int64     `json:"duration_ms"`
	At         time.Time `json:"at"`
}

type pipelineTestDetail struct {
	Test pipelineTestSummary `json:"test"`
	// Results are newest first.
	Total   int                  `json:"total"`
	Limit   int                  `json:"limit"`
	Offset  int                  `json:"offset"`
	Results []pipelineTestResult `json:"results"`
	// Truncated means only the newest results were read.
	Truncated bool `json:"truncated,omitempty"`
}

// testHistoryScope resolves the pipeline named in the URL, its history store and the run to judge against.
func (rt *Router) testHistoryScope(w http.ResponseWriter, r *http.Request) (pipelineTestHistoryStore, store.Pipeline, *store.PipelineTestRun, bool) {
	// ref: df55b04c92e6
	if !rt.pipelinesReady(w) {
		return nil, store.Pipeline{}, nil, false
	}
	st, ok := rt.pipelineStore.(pipelineTestHistoryStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "test history is not available on this control plane")
		return nil, store.Pipeline{}, nil, false
	}
	p, ok := rt.loadPipeline(w, r)
	if !ok {
		return nil, store.Pipeline{}, nil, false
	}
	latest, err := st.LatestPipelineTestRun(r.Context(), p.ID, r.URL.Query().Get("ref"))
	if errors.Is(err, store.ErrNoPipelineTestResults) {
		return st, p, nil, true
	}
	if err != nil {
		rt.internalError(w, "api: latest test run failed", err)
		return nil, store.Pipeline{}, nil, false
	}
	return st, p, &latest, true
}

func testPageParams(w http.ResponseWriter, r *http.Request) (limit, offset int, ok bool) {
	limit = testPageDefault
	for key, dst := range map[string]*int{"limit": &limit, "offset": &offset} {
		raw := r.URL.Query().Get(key)
		if raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || (key == "limit" && n == 0) {
			writeError(w, http.StatusBadRequest, key+" must be a positive number")
			return 0, 0, false
		}
		*dst = n
	}
	return min(limit, testPageMax), offset, true
}

func pageOf[T any](all []T, limit, offset int) []T {
	from := min(offset, len(all))
	return append([]T{}, all[from:from+min(limit, len(all)-from)]...)
}

func toTestSummary(t store.PipelineTest, tr pipeline.TestTrend) pipelineTestSummary {
	s := pipelineTestSummary{ID: t.ID, Job: t.JobKey, Suite: t.Suite, Class: t.Class, Name: t.Name,
		Runs: tr.Runs, Passed: tr.Passed, Failed: tr.Failed, Skipped: tr.Skipped,
		LastStatus: tr.Last.Status, LastRunID: tr.Last.RunID, LastRunNumber: tr.Last.RunNumber, LastRunAt: tr.Last.At,
		AvgDurationMS: tr.AvgDurationMS, Flips: tr.Flips, Flaky: tr.Flaky, FlakyReason: tr.FlakyReason, NewlyFailing: tr.NewlyFailing}
	if tr.LastPass != nil {
		s.LastPassNumber, s.LastPassSHA = tr.LastPass.RunNumber, tr.LastPass.CommitSHA
	}
	return s
}

func flagRank(s pipelineTestSummary) int {
	switch {
	case s.NewlyFailing:
		return 0
	case s.Flaky:
		return 1
	}
	return 2
}

// sortTests orders each list by what its reader looks for first; ties fall back to identity.
func sortTests(list string, tests []pipelineTestSummary) {
	slices.SortFunc(tests, func(a, b pipelineTestSummary) int {
		var first int
		switch list {
		case testListFlaky:
			first = cmp.Or(cmp.Compare(b.Flips, a.Flips), cmp.Compare(b.Failed, a.Failed))
		case testListAll:
			first = cmp.Or(cmp.Compare(flagRank(a), flagRank(b)), cmp.Compare(b.Failed, a.Failed))
		}
		return cmp.Or(first, cmp.Compare(a.Job, b.Job), cmp.Compare(a.Suite, b.Suite),
			cmp.Compare(a.Class, b.Class), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
}

// handleListPipelineTests handles GET .../pipelines/{pname}/tests: per test history, or with
// filter=flaky or filter=new_failures only those tests.
func (rt *Router) handleListPipelineTests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list := cmp.Or(q.Get("filter"), testListAll)
	if list != testListAll && list != testListFlaky && list != testListNewFailures {
		writeError(w, http.StatusBadRequest, "filter must be all, flaky or new_failures")
		return
	}
	limit, offset, ok := testPageParams(w, r)
	if !ok {
		return
	}
	st, p, latest, ok := rt.testHistoryScope(w, r)
	if !ok {
		return
	}
	flips := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyPipelineTestHistoryFlakyFlips)
	mutes, muted, err := rt.activeTestMutes(r.Context(), st, p.ID)
	if err != nil {
		rt.internalError(w, "api: read test mutes failed", err)
		return
	}
	var tests []pipelineTestSummary
	filter := store.PipelineTestFilter{Ref: q.Get("ref"), JobKey: q.Get("job"), Query: q.Get("q"),
		MaxRows: rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyPipelineTestHistoryMaxScanRows)}
	truncated, err := st.ScanPipelineTestHistory(r.Context(), p.ID, filter, func(t store.PipelineTest, obs []store.PipelineTestObservation) {
		tr := pipeline.AnalyzeTest(obs, latest, flips)
		if list == testListFlaky && !tr.Flaky || list == testListNewFailures && !tr.NewlyFailing {
			return
		}
		s := toTestSummary(t, tr)
		s.Mute = muted[testIdentity{t.JobKey, t.Suite, t.Class, t.Name}]
		tests = append(tests, s)
	})
	if err != nil {
		rt.internalError(w, "api: read test history failed", err)
		return
	}
	sortTests(list, tests)
	page := pipelineTestPage{Total: len(tests), Limit: limit, Offset: offset, Tests: pageOf(tests, limit, offset), Truncated: truncated,
		Mutes: mutes, MuteMaxDays: rt.testMuteMaxDays(r.Context())}
	if latest != nil {
		page.LatestRun = &pipelineTestRunRef{ID: latest.ID, Number: latest.Number, Ref: latest.Ref, CommitSHA: latest.CommitSHA}
	}
	writeJSON(w, http.StatusOK, page)
}

// handleGetPipelineTest handles GET .../pipelines/{pname}/tests/{tid}: one test's results.
func (rt *Router) handleGetPipelineTest(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("tid"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "test not found")
		return
	}
	limit, offset, ok := testPageParams(w, r)
	if !ok {
		return
	}
	st, p, latest, ok := rt.testHistoryScope(w, r)
	if !ok {
		return
	}
	flips := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyPipelineTestHistoryFlakyFlips)
	_, muted, err := rt.activeTestMutes(r.Context(), st, p.ID)
	if err != nil {
		rt.internalError(w, "api: read test mutes failed", err)
		return
	}
	var detail *pipelineTestDetail
	// The scan is bound to this pipeline, so an id from another one is simply not found.
	filter := store.PipelineTestFilter{Ref: r.URL.Query().Get("ref"), TestID: id,
		MaxRows: rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyPipelineTestHistoryMaxScanRows)}
	truncated, err := st.ScanPipelineTestHistory(r.Context(), p.ID, filter, func(t store.PipelineTest, obs []store.PipelineTestObservation) {
		results := make([]pipelineTestResult, 0, len(obs))
		for _, o := range slices.Backward(obs) {
			results = append(results, pipelineTestResult{RunID: o.RunID, RunNumber: o.RunNumber, Ref: o.Ref, CommitSHA: o.CommitSHA,
				Status: o.Status, Mixed: o.Mixed, DurationMS: o.DurationMS, At: o.At})
		}
		detail = &pipelineTestDetail{Test: toTestSummary(t, pipeline.AnalyzeTest(obs, latest, flips)),
			Total: len(results), Limit: limit, Offset: offset, Results: pageOf(results, limit, offset)}
		detail.Test.Mute = muted[testIdentity{t.JobKey, t.Suite, t.Class, t.Name}]
	})
	if err != nil {
		rt.internalError(w, "api: read test history failed", err)
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "test not found")
		return
	}
	detail.Truncated = truncated
	writeJSON(w, http.StatusOK, detail)
}
