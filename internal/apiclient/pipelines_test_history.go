package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// PipelineTestsQuery filters a test history read. Empty fields are not sent.
type PipelineTestsQuery struct {
	// Filter is all, flaky or new_failures.
	Filter string
	Ref    string
	Job    string
	Search string
	Limit  int
	Offset int
}

func (q PipelineTestsQuery) encode() string {
	// ref: cbfd36cb4e4b
	v := url.Values{}
	for k, val := range map[string]string{"filter": q.Filter, "ref": q.Ref, "job": q.Job, "q": q.Search} {
		if val != "" {
			v.Set(k, val)
		}
	}
	for k, n := range map[string]int{"limit": q.Limit, "offset": q.Offset} {
		if n > 0 {
			v.Set(k, strconv.Itoa(n))
		}
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

// PipelineTestRunRef is the run newly failing tests are judged against.
type PipelineTestRunRef struct {
	ID        string `json:"id"`
	Number    int    `json:"number"`
	Ref       string `json:"ref"`
	CommitSHA string `json:"commit_sha"`
}

// PipelineTestSummary is one test across its recorded runs.
type PipelineTestSummary struct {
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
	Mute *PipelineTestMute `json:"mute,omitempty"`
}

// PipelineTestMute is a live mute of one test.
type PipelineTestMute struct {
	ID        int64     `json:"id"`
	Job       string    `json:"job"`
	Suite     string    `json:"suite,omitempty"`
	Class     string    `json:"class,omitempty"`
	Name      string    `json:"name"`
	Reason    string    `json:"reason"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// PipelineTestPage is one page of a pipeline's tests.
type PipelineTestPage struct {
	LatestRun *PipelineTestRunRef   `json:"latest_run,omitempty"`
	Total     int                   `json:"total"`
	Limit     int                   `json:"limit"`
	Offset    int                   `json:"offset"`
	Tests     []PipelineTestSummary `json:"tests"`
	Truncated bool                  `json:"truncated,omitempty"`
	// Mutes lists every live mute of the pipeline.
	Mutes       []PipelineTestMute `json:"mutes"`
	MuteMaxDays int                `json:"mute_max_days"`
}

// PipelineTestResult is one test's result in one run.
type PipelineTestResult struct {
	RunID      string    `json:"run_id"`
	RunNumber  int       `json:"run_number"`
	Ref        string    `json:"ref"`
	CommitSHA  string    `json:"commit_sha"`
	Status     string    `json:"status"`
	Mixed      bool      `json:"mixed,omitempty"`
	DurationMS int64     `json:"duration_ms"`
	At         time.Time `json:"at"`
}

// PipelineTestDetail is one test with a page of its results, newest first.
type PipelineTestDetail struct {
	Test    PipelineTestSummary  `json:"test"`
	Total   int                  `json:"total"`
	Limit   int                  `json:"limit"`
	Offset  int                  `json:"offset"`
	Results []PipelineTestResult `json:"results"`
	// Truncated means only the newest results were read.
	Truncated bool `json:"truncated,omitempty"`
}

// ListPipelineTests calls GET .../pipelines/{name}/tests.
func (c *Client) ListPipelineTests(ctx context.Context, app, name string, q PipelineTestsQuery) (PipelineTestPage, error) {
	var out PipelineTestPage
	return out, c.do(ctx, http.MethodGet, pipelinePath(app, "pipelines", name, "tests")+q.encode(), nil, &out)
}

// GetPipelineTest calls GET .../pipelines/{name}/tests/{id}.
func (c *Client) GetPipelineTest(ctx context.Context, app, name string, id int64, q PipelineTestsQuery) (PipelineTestDetail, error) {
	var out PipelineTestDetail
	return out, c.do(ctx, http.MethodGet, pipelinePath(app, "pipelines", name, "tests", strconv.FormatInt(id, 10))+q.encode(), nil, &out)
}

// MutePipelineTest calls POST .../pipelines/{name}/tests/{id}/mute.
func (c *Client) MutePipelineTest(ctx context.Context, app, name string, id int64, reason string, days int) (PipelineTestMute, error) {
	var out PipelineTestMute
	body := map[string]any{"reason": reason, "days": days}
	return out, c.do(ctx, http.MethodPost, pipelinePath(app, "pipelines", name, "tests", strconv.FormatInt(id, 10), "mute"), body, &out)
}

// UnmutePipelineTest calls DELETE .../pipelines/{name}/test-mutes/{id}.
func (c *Client) UnmutePipelineTest(ctx context.Context, app, name string, muteID int64) error {
	return c.do(ctx, http.MethodDelete, pipelinePath(app, "pipelines", name, "test-mutes", strconv.FormatInt(muteID, 10)), nil, nil)
}
