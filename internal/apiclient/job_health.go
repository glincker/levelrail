package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// JobHealthChange sets one field of a job; From is the value it replaces.
type JobHealthChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// JobHealthRow mirrors internal/api's jobHealthRow.
type JobHealthRow struct {
	App                     string           `json:"app"`
	JobID                   string           `json:"job_id"`
	Name                    string           `json:"name"`
	Mode                    string           `json:"mode"`
	Enabled                 bool             `json:"enabled"`
	Declared                bool             `json:"declared,omitempty"`
	Runs                    int              `json:"runs"`
	From                    *time.Time       `json:"from,omitempty"`
	To                      *time.Time       `json:"to,omitempty"`
	MedianMS                int64            `json:"median_ms"`
	P95MS                   int64            `json:"p95_ms"`
	LongestMS               int64            `json:"longest_ms"`
	SlowerPercent           int              `json:"slower_percent,omitempty"`
	Overlaps                int              `json:"overlaps"`
	Skipped                 int              `json:"skipped"`
	Timeouts                int              `json:"timeouts"`
	MemoryKills             int              `json:"memory_kills"`
	EffectiveTimeoutSeconds int              `json:"effective_timeout_seconds"`
	TooFew                  bool             `json:"too_few,omitempty"`
	Finding                 string           `json:"finding,omitempty"`
	Note                    string           `json:"note,omitempty"`
	Change                  *JobHealthChange `json:"change,omitempty"`
	PlanHash                string           `json:"plan_hash,omitempty"`
	Error                   string           `json:"error,omitempty"`
}

// JobHealth is the answer of GET /api/v1/jobs/health.
type JobHealth struct {
	MinRuns int            `json:"min_runs"`
	Jobs    []JobHealthRow `json:"jobs"`
	// Truncated means the server cut the list; ask per app to see the rest.
	Truncated bool `json:"truncated,omitempty"`
}

// JobHealth calls GET /api/v1/jobs/health, for one app when app is set.
func (c *Client) JobHealth(ctx context.Context, app string) (JobHealth, error) {
	// ref: a326acd140ce
	q := url.Values{}
	if app != "" {
		q.Set("app", app)
	}
	return getJSON[JobHealth](ctx, c, "/api/v1/jobs/health"+queryString(q))
}

// JobTuneItem is one change to apply, with the plan hash that was shown.
type JobTuneItem struct {
	App      string `json:"app"`
	JobID    string `json:"job_id"`
	Field    string `json:"field"`
	From     string `json:"from"`
	To       string `json:"to"`
	PlanHash string `json:"plan_hash"`
}

// JobTuneResult says what became of one change.
type JobTuneResult struct {
	App        string `json:"app"`
	JobID      string `json:"job_id"`
	Field      string `json:"field"`
	From       string `json:"from"`
	To         string `json:"to"`
	Status     string `json:"status"`
	Message    string `json:"message,omitempty"`
	UndoHash   string `json:"undo_hash,omitempty"`
	RunStarted bool   `json:"run_started,omitempty"`
}

// JobTuneApplied is the answer of POST /api/v1/jobs/health/apply.
type JobTuneApplied struct {
	DryRun  bool            `json:"dry_run,omitempty"`
	Applied int             `json:"applied"`
	Results []JobTuneResult `json:"results"`
}

// ApplyJobHealth calls POST /api/v1/jobs/health/apply.
func (c *Client) ApplyJobHealth(ctx context.Context, items []JobTuneItem, run, dryRun bool) (JobTuneApplied, error) {
	var out JobTuneApplied
	body := struct {
		Items  []JobTuneItem `json:"items"`
		Run    bool          `json:"run,omitempty"`
		DryRun bool          `json:"dry_run,omitempty"`
	}{items, run, dryRun}
	err := c.do(ctx, http.MethodPost, "/api/v1/jobs/health/apply", body, &out)
	return out, err
}
