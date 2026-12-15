package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// AppAtState mirrors internal/timetravel.State. Env carries key names only.
type AppAtState struct {
	App      string    `json:"app"`
	At       time.Time `json:"at"`
	Revision struct {
		N     int       `json:"n"`
		At    time.Time `json:"at"`
		Actor string    `json:"actor"`
	} `json:"revision"`
	Deploy *struct {
		ID          string    `json:"id"`
		Image       string    `json:"image"`
		ImageDigest string    `json:"image_digest,omitempty"`
		CommitSHA   string    `json:"commit_sha,omitempty"`
		Source      string    `json:"source,omitempty"`
		StartedAt   time.Time `json:"started_at"`
	} `json:"deploy,omitempty"`
	EnvKeys    []string `json:"env_keys"`
	SecretRefs []string `json:"secret_refs"`
	Domains    []string `json:"domains"`
	Replicas   int      `json:"replicas"`
	Strategy   string   `json:"strategy,omitempty"`
}

// AppDiff mirrors internal/timetravel.Diff.
type AppDiff struct {
	App          string              `json:"app"`
	From         time.Time           `json:"from"`
	To           time.Time           `json:"to"`
	FromRevision int                 `json:"from_revision"`
	ToRevision   int                 `json:"to_revision"`
	Changes      []ConfigFieldChange `json:"changes"`
}

// GetAppAt calls GET /api/v1/apps/{name}/at.
func (c *Client) GetAppAt(ctx context.Context, name string, t time.Time) (*AppAtState, error) {
	// ref: 638061dfaa4d
	var out AppAtState
	q := url.Values{"t": {t.UTC().Format(time.RFC3339Nano)}}
	if err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/at?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetAppDiff calls GET /api/v1/apps/{name}/diff. A zero to means now.
func (c *Client) GetAppDiff(ctx context.Context, name string, from, to time.Time) (*AppDiff, error) {
	var out AppDiff
	q := url.Values{"from": {from.UTC().Format(time.RFC3339Nano)}}
	if !to.IsZero() {
		q.Set("to", to.UTC().Format(time.RFC3339Nano))
	}
	if err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/diff?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RevertAppAt calls POST /api/v1/apps/{name}/at/revert. dryRun only previews.
func (c *Client) RevertAppAt(ctx context.Context, name string, t time.Time, dryRun bool) (*RevertResult, error) {
	var out RevertResult
	q := url.Values{"t": {t.UTC().Format(time.RFC3339Nano)}}
	if !dryRun {
		q.Set("dry_run", "false")
	}
	if err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/at/revert?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
