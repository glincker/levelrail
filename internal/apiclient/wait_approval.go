package apiclient

import (
	"context"
	"fmt"
	"time"
)

// ApprovalSettled reports whether an approval status can no longer change.
func ApprovalSettled(status string) bool {
	// ref: 6c2789da127c
	switch status {
	case "approved", "rejected", "expired":
		return true
	}
	return false
}

// WaitForDeployApproval polls until the approval is decided or opts.Window
// elapses, returning the last state read and whether it is settled.
func (c *Client) WaitForDeployApproval(ctx context.Context, id string, opts WaitOptions) (DeployApprovalResource, bool, error) {
	if opts.Interval <= 0 {
		opts.Interval = 2 * time.Second
	}
	var deadline <-chan time.Time
	if opts.Window > 0 {
		timer := time.NewTimer(opts.Window)
		defer timer.Stop()
		deadline = timer.C
	}
	ticker := time.NewTicker(opts.Interval)
	defer ticker.Stop()

	var last DeployApprovalResource
	seen := false
	for {
		a, err := c.GetDeployApproval(ctx, id)
		switch {
		case err == nil:
			last, seen = a, true
			if ApprovalSettled(a.Status) {
				return a, true, nil
			}
		case !seen || ctx.Err() != nil || !transientError(err):
			return last, false, fmt.Errorf("get deploy approval %q: %w", id, err)
		}
		select {
		case <-ctx.Done():
			return last, false, ctx.Err()
		case <-deadline:
			return last, false, nil
		case <-ticker.C:
		}
	}
}
