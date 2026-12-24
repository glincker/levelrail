package apiclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Deploy outcomes reported by GetDeploy.
const (
	DeployOutcomeInProgress = "in_progress"
	DeployOutcomeHealthy    = "healthy"
	DeployOutcomeStopped    = "stopped"
)

// WaitOptions bounds one WaitForDeploy call.
type WaitOptions struct {
	// Interval is the poll period.
	Interval time.Duration
	// Window caps how long this call blocks; zero means until ctx ends.
	Window time.Duration
	// Progress, when set, sees every successful read, the last one included.
	Progress func(DeployAttemptResource)
}

// WaitResult is the last state WaitForDeploy observed.
type WaitResult struct {
	Deploy DeployAttemptResource
	// Done is false when the window elapsed before the deploy finished.
	Done bool
}

// transientError is a failed connection or a gateway answering for a restarting server.
func transientError(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr) || errors.Is(err, io.ErrUnexpectedEOF)
}

// WaitForDeploy polls one deploy until it is healthy, failed, canceled,
// superseded or blocked, or the window elapses. An empty or "latest" deployID
// is resolved once to a concrete id, so a newer deploy cannot take over the
// wait. After one good read a short API outage is retried within the window.
func (c *Client) WaitForDeploy(ctx context.Context, name, deployID string, opts WaitOptions) (WaitResult, error) {
	if opts.Interval <= 0 {
		opts.Interval = 2 * time.Second
	}
	if deployID == "" {
		deployID = "latest"
	}
	var deadline <-chan time.Time
	if opts.Window > 0 {
		timer := time.NewTimer(opts.Window)
		defer timer.Stop()
		deadline = timer.C
	}
	ticker := time.NewTicker(opts.Interval)
	defer ticker.Stop()

	var last DeployAttemptResource
	seen := false
	for {
		d, err := c.GetDeploy(ctx, name, deployID)
		switch {
		case err == nil:
			last, seen = d, true
			deployID = d.ID
			if opts.Progress != nil {
				opts.Progress(d)
			}
			if d.Outcome != "" && d.Outcome != DeployOutcomeInProgress {
				return WaitResult{Deploy: d, Done: true}, nil
			}
		case !seen || ctx.Err() != nil || !transientError(err):
			return WaitResult{Deploy: last}, fmt.Errorf("get deploy %q for app %q: %w", deployID, name, err)
		}
		select {
		case <-ctx.Done():
			return WaitResult{Deploy: last}, ctx.Err()
		case <-deadline:
			return WaitResult{Deploy: last}, nil
		case <-ticker.C:
		}
	}
}
