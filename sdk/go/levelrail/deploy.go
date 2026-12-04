package levelrail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"time"
)

// Deploy outcomes reported by one deploy.
const (
	OutcomeInProgress = "in_progress"
	OutcomeHealthy    = "healthy"
)

// Defaults of WaitOptions and FollowOptions zero values.
const (
	DefaultDeployPoll    = 2 * time.Second
	DefaultDeployTimeout = 10 * time.Minute
	DefaultFollowQuiet   = 2 * time.Second
)

// DeployFailure says why a deploy did not become healthy.
type DeployFailure struct {
	Code         string `json:"code"`
	Cause        string `json:"cause"`
	FailingStep  string `json:"failing_step"`
	SuggestedFix string `json:"suggested_fix"`
}

// Deploy is the typed part of one deploy attempt.
type Deploy struct {
	ID            string         `json:"id"`
	Status        string         `json:"status"`
	Outcome       string         `json:"outcome"`
	OutcomeReason string         `json:"outcome_reason"`
	Error         string         `json:"error"`
	Failure       *DeployFailure `json:"failure"`
}

// Done reports whether the deploy reached a final outcome.
func (d Deploy) Done() bool { return d.Outcome != "" && d.Outcome != OutcomeInProgress }

// DeployError is a deploy that finished without becoming healthy.
type DeployError struct {
	App    string
	Deploy Deploy
}

// Reason is the most specific explanation the server gave.
func (e *DeployError) Reason() string {
	if f := e.Deploy.Failure; f != nil && f.Cause != "" {
		return f.Cause
	}
	if e.Deploy.OutcomeReason != "" {
		return e.Deploy.OutcomeReason
	}
	return e.Deploy.Error
}

func (e *DeployError) Error() string {
	msg := fmt.Sprintf("levelrail: deploy %s of %q: %s", e.Deploy.ID, e.App, e.Deploy.Outcome)
	if r := e.Reason(); r != "" {
		msg += ": " + r
	}
	return msg
}

// DeployTimeoutError is a deploy still unfinished when the wait gave up.
type DeployTimeoutError struct {
	App    string
	Deploy Deploy
	After  time.Duration
}

func (e *DeployTimeoutError) Error() string {
	return fmt.Sprintf("levelrail: deploy %s of %q still unfinished after %s", e.Deploy.ID, e.App, e.After)
}

// WaitOptions bounds WaitForDeploy. Zero values use the defaults.
type WaitOptions struct {
	Interval time.Duration
	Timeout  time.Duration
}

// GetDeploy returns one deploy; the id "latest" names the newest one.
func (c *Client) GetDeploy(ctx context.Context, app, deployID string) (Deploy, error) {
	if deployID == "" {
		deployID = "latest"
	}
	var out Deploy
	_, err := c.Invoke(ctx, "handleGetDeploy", []string{app, deployID}, nil, nil, &out)
	return out, err
}

// WaitForDeploy blocks until the deploy is healthy. It returns *DeployError for
// any other final outcome and *DeployTimeoutError when the timeout elapses. An
// empty or "latest" id is resolved once, so a newer deploy cannot take over.
func (c *Client) WaitForDeploy(ctx context.Context, app, deployID string, o WaitOptions) (Deploy, error) {
	if o.Interval <= 0 {
		o.Interval = DefaultDeployPoll
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultDeployTimeout
	}
	wctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	last := Deploy{ID: deployID}
	timedOut := func() bool { return ctx.Err() == nil && errors.Is(wctx.Err(), context.DeadlineExceeded) }
	for {
		d, err := c.GetDeploy(wctx, app, last.ID)
		if err != nil {
			if timedOut() {
				return last, &DeployTimeoutError{App: app, Deploy: last, After: o.Timeout}
			}
			return last, err
		}
		last = d
		if d.Done() {
			if d.Outcome != OutcomeHealthy {
				return d, &DeployError{App: app, Deploy: d}
			}
			return d, nil
		}
		select {
		case <-wctx.Done():
			if timedOut() {
				return last, &DeployTimeoutError{App: app, Deploy: last, After: o.Timeout}
			}
			return last, ctx.Err()
		case <-time.After(o.Interval):
		}
	}
}

// LogLine is one line of a deploy log.
type LogLine struct {
	Line   string `json:"line"`
	Stream string `json:"stream"`
	At     string `json:"at"`
}

// FollowOptions tunes FollowDeployLog. Zero values use the defaults.
type FollowOptions struct {
	// Interval is how often the deploy outcome is checked.
	Interval time.Duration
	// Quiet is how long a finished deploy's log must be silent before it ends.
	Quiet time.Duration
}

type logFrame struct {
	line LogLine
	err  error
}

// FollowDeployLog yields the log of one deploy as it is written and ends once
// the deploy is finished and its log is quiet, or the server closes the stream.
// The server holds the stream open, so the outcome is polled alongside it.
func (c *Client) FollowDeployLog(ctx context.Context, app, deployID string, o FollowOptions) iter.Seq2[LogLine, error] {
	if o.Interval <= 0 {
		o.Interval = DefaultDeployPoll
	}
	if o.Quiet <= 0 {
		o.Quiet = DefaultFollowQuiet
	}
	return func(yield func(LogLine, error) bool) {
		d, err := c.GetDeploy(ctx, app, deployID)
		if err != nil {
			yield(LogLine{}, err)
			return
		}
		sctx, cancel := context.WithCancel(ctx)
		defer cancel()
		resp, err := c.request(sctx, "handleDeployLogStream", []string{app, d.ID}, nil, nil, "text/event-stream")
		if err != nil {
			yield(LogLine{}, err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		frames := make(chan logFrame)
		go func() {
			defer close(frames)
			for raw, err := range ReadSSEMax(resp.Body, c.frame) {
				f := logFrame{err: err}
				if err == nil && (json.Unmarshal([]byte(raw.Data), &f.line) != nil || raw.Event != "") {
					continue
				}
				select {
				case frames <- f:
				case <-sctx.Done():
					return
				}
			}
		}()
		tick := time.NewTicker(o.Interval)
		defer tick.Stop()
		done, lastLine := d.Done(), time.Now()
		for {
			var quiet <-chan time.Time
			if done {
				quiet = time.After(time.Until(lastLine.Add(o.Quiet)))
			}
			select {
			case <-ctx.Done():
				yield(LogLine{}, ctx.Err())
				return
			case f, ok := <-frames:
				if !ok {
					return
				}
				lastLine = time.Now()
				if !yield(f.line, f.err) || f.err != nil {
					return
				}
			case <-quiet:
				return
			case <-tick.C:
				if done {
					continue
				}
				cur, err := c.GetDeploy(ctx, app, d.ID)
				if err != nil {
					yield(LogLine{}, err)
					return
				}
				if done = cur.Done(); done {
					lastLine = time.Now()
				}
			}
		}
	}
}
