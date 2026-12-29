package apiclient

import (
	"context"
	"net/http"
	"time"
)

// RehydrateBackup is the backup a rehydrate item restores from.
type RehydrateBackup struct {
	ID         string    `json:"id"`
	FinishedAt time.Time `json:"finished_at"`
	SizeBytes  int64     `json:"size_bytes"`
	AgeSeconds int64     `json:"age_seconds"`
}

// RehydrateItem is one resource in a whole-server recovery plan or report.
type RehydrateItem struct {
	ID        string           `json:"id"`
	Kind      string           `json:"kind"`
	App       string           `json:"app,omitempty"`
	Volume    string           `json:"volume,omitempty"`
	Database  string           `json:"database,omitempty"`
	Engine    string           `json:"engine,omitempty"`
	Status    string           `json:"status"`
	Reason    string           `json:"reason,omitempty"`
	Backup    *RehydrateBackup `json:"backup,omitempty"`
	RestoreID string           `json:"restore_id,omitempty"`
	Error     string           `json:"error,omitempty"`
}

// RehydrateSummary counts items by outcome.
type RehydrateSummary struct {
	Total                 int   `json:"total"`
	Restorable            int   `json:"restorable"`
	Succeeded             int   `json:"succeeded"`
	Failed                int   `json:"failed"`
	Skipped               int   `json:"skipped"`
	Blocked               int   `json:"blocked"`
	WorstBackupAgeSeconds int64 `json:"worst_backup_age_seconds"`
	EstimateSeconds       int64 `json:"estimate_seconds,omitempty"`
}

// RehydrateReport is the plan or DR report of a whole-server recovery.
type RehydrateReport struct {
	ID                  string           `json:"id"`
	Mode                string           `json:"mode"`
	State               string           `json:"state"`
	GeneratedAt         time.Time        `json:"generated_at"`
	FinishedAt          *time.Time       `json:"finished_at,omitempty"`
	MaxBackupAgeSeconds int64            `json:"max_backup_age_seconds"`
	Concurrency         int              `json:"concurrency"`
	AllowStale          bool             `json:"allow_stale"`
	Items               []RehydrateItem  `json:"items"`
	Summary             RehydrateSummary `json:"summary"`
	// Held lists the apps the run keeps stopped until their data is in.
	Held []RehydrateHeldApp `json:"held_apps,omitempty"`
	// Outcome is what came back and what did not. Nil on a plan and from older servers.
	Outcome *RehydrateOutcome `json:"outcome,omitempty"`
}

// RehydrateOutcomeItem says what is known about one database or volume.
type RehydrateOutcomeItem struct {
	ID       string     `json:"id"`
	Result   string     `json:"result"`
	Reason   string     `json:"reason,omitempty"`
	DataAsOf *time.Time `json:"data_as_of,omitempty"`
}

// RehydrateOutcome is the recovered-versus-lost account of a run.
type RehydrateOutcome struct {
	Final          bool                   `json:"final"`
	Recovered      int                    `json:"recovered"`
	NotRecovered   int                    `json:"not_recovered"`
	NoBackup       int                    `json:"no_backup"`
	Unknown        int                    `json:"unknown"`
	NoData         int                    `json:"nothing_to_recover"`
	OldestDataAsOf *time.Time             `json:"oldest_data_as_of,omitempty"`
	Items          []RehydrateOutcomeItem `json:"items"`
}

// RehydrateHeldApp is an app a recovery run stopped.
type RehydrateHeldApp struct {
	App      string `json:"app"`
	Released bool   `json:"released"`
	Reason   string `json:"reason,omitempty"`
}

// RehydrateRequest narrows a plan or a run.
type RehydrateRequest struct {
	AllowStale bool `json:"allow_stale"`
	// OnlyFailed retries what the last run failed or blocked. Run only.
	OnlyFailed bool `json:"only_failed,omitempty"`
	// Items narrows a retry to these item IDs. Run only.
	Items []string `json:"items,omitempty"`
	Skip  []string `json:"skip,omitempty"`
	// Overwrite names volume item IDs ("all" for every one) that may be replaced although they hold files.
	Overwrite []string     `json:"overwrite,omitempty"`
	StepUp    *StepUpProof `json:"step_up,omitempty"`
}

// PlanRehydrate calls POST /api/v1/control-plane/rehydrate/plan (a dry run).
func (c *Client) PlanRehydrate(ctx context.Context, req RehydrateRequest) (RehydrateReport, error) {
	var out RehydrateReport
	err := c.do(ctx, http.MethodPost, "/api/v1/control-plane/rehydrate/plan", req, &out)
	return out, err
}

// RunRehydrate calls POST /api/v1/control-plane/rehydrate/run.
func (c *Client) RunRehydrate(ctx context.Context, req RehydrateRequest) (RehydrateReport, error) {
	var out RehydrateReport
	err := c.do(ctx, http.MethodPost, "/api/v1/control-plane/rehydrate/run", req, &out)
	return out, err
}

// CancelRehydrate calls POST /api/v1/control-plane/rehydrate/cancel.
func (c *Client) CancelRehydrate(ctx context.Context) (RehydrateReport, error) {
	var out RehydrateReport
	err := c.do(ctx, http.MethodPost, "/api/v1/control-plane/rehydrate/cancel", nil, &out)
	return out, err
}

// GetRehydrateReport calls GET /api/v1/control-plane/rehydrate/report.
func (c *Client) GetRehydrateReport(ctx context.Context) (RehydrateReport, error) {
	return getJSON[RehydrateReport](ctx, c, "/api/v1/control-plane/rehydrate/report")
}
