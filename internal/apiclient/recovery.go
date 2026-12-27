package apiclient

import (
	"context"
	"net/url"
	"strings"
	"time"
)

// RecoveryItem is one failure GET /api/v1/recovery lists, with whether it can be rerun.
type RecoveryItem struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	RunID    string `json:"run_id,omitempty"`
	App      string `json:"app,omitempty"`
	Database string `json:"database,omitempty"`
	Volume   string `json:"volume,omitempty"`
	// Service is a database service of the compose app in App.
	Service     string    `json:"service,omitempty"`
	TargetID    string    `json:"target_id,omitempty"`
	ProjectID   string    `json:"project_id,omitempty"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	FailedAt    time.Time `json:"failed_at"`
	Failure     string    `json:"failure"`
	Failures    int       `json:"failures"`
	CanRerun    bool      `json:"can_rerun"`
	Blocked     string    `json:"blocked,omitempty"`
	BlockedText string    `json:"blocked_text,omitempty"`
	SideEffects []string  `json:"side_effects"`
	NeedsPick   bool      `json:"needs_pick"`
	PickReasons []string  `json:"pick_reasons,omitempty"`
	PickText    string    `json:"pick_text,omitempty"`
	// Rerun is set on a pipeline run that can be rerun.
	Rerun *RecoveryRerunEffects `json:"rerun,omitempty"`
}

// RecoveryRerunEffects is what repeating a pipeline run can change beyond the run itself.
type RecoveryRerunEffects struct {
	Known           bool     `json:"known"`
	Targets         []string `json:"targets,omitempty"`
	HiddenTargets   int      `json:"hidden_targets,omitempty"`
	Starts          []string `json:"starts,omitempty"`
	NewerDeployment bool     `json:"newer_deployment,omitempty"`
}

// RecoveryKind groups the failures of one kind. State is ok, not_checked, no_access or off.
type RecoveryKind struct {
	Kind  string         `json:"kind"`
	State string         `json:"state"`
	Note  string         `json:"note,omitempty"`
	More  bool           `json:"more"`
	Items []RecoveryItem `json:"items"`
}

// Recovery is the GET /api/v1/recovery response.
type Recovery struct {
	Since       time.Time      `json:"since"`
	Until       time.Time      `json:"until"`
	GeneratedAt time.Time      `json:"generated_at"`
	Failed      int            `json:"failed"`
	CanRerun    int            `json:"can_rerun"`
	NeedsPick   int            `json:"needs_pick"`
	NotChecked  []string       `json:"not_checked"`
	Kinds       []RecoveryKind `json:"kinds"`
}

// RecoveryQuery limits GetRecovery. Zero fields are not sent.
type RecoveryQuery struct {
	Since, Until time.Time
	Kinds        []string
	App          string
}

// GetRecovery calls GET /api/v1/recovery: what failed in a window. It starts nothing.
func (c *Client) GetRecovery(ctx context.Context, q RecoveryQuery) (Recovery, error) {
	// ref: 355ab863c2cd
	v := url.Values{}
	if !q.Since.IsZero() {
		v.Set("since", q.Since.UTC().Format(time.RFC3339Nano))
	}
	if !q.Until.IsZero() {
		v.Set("until", q.Until.UTC().Format(time.RFC3339Nano))
	}
	if len(q.Kinds) > 0 {
		v.Set("kind", strings.Join(q.Kinds, ","))
	}
	if q.App != "" {
		v.Set("app", q.App)
	}
	path := "/api/v1/recovery"
	if enc := v.Encode(); enc != "" {
		path += "?" + enc
	}
	return getJSON[Recovery](ctx, c, path)
}
