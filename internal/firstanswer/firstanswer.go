// Package firstanswer waits for a newly installed template to answer and reports when it did.
// A result never carries a login value or a response body.
package firstanswer

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/deploysmoke"
	"github.com/glincker/levelrail/internal/store"
)

// What the wait ended with. NotChecked says nothing about the app.
const (
	Answered     = "answered"
	NotAnswering = "not_answering"
	NotChecked   = "not_checked"
)

// answerStatus counts a redirect or a sign-in refusal as an answer: the app is up.
const answerStatus = deploysmoke.DefaultStatus + ",401,403"

const (
	defaultTimeout        = 5 * time.Minute
	defaultInterval       = 3 * time.Second
	defaultAttemptTimeout = 5 * time.Second
)

// Asker asks an app its checks once. *deploysmoke.Runner satisfies it.
type Asker interface {
	Run(ctx context.Context, svc store.DesiredService, checks []store.SmokeCheck, timeout time.Duration, containerID string) deploysmoke.Report
}

// Options bounds the wait; zero fields take the defaults.
type Options struct {
	Timeout        time.Duration
	Interval       time.Duration
	AttemptTimeout time.Duration
}

// Result is the record of one wait.
type Result struct {
	Service   string    `json:"service"`
	Path      string    `json:"path"`
	Status    string    `json:"status"`
	CheckedAt time.Time `json:"checked_at"`
	// TookMs is the time from the install to the first answer, zero without one.
	TookMs    int64  `json:"took_ms,omitempty"`
	Code      int    `json:"code,omitempty"`
	LatencyMs int64  `json:"latency_ms,omitempty"`
	Attempts  int    `json:"attempts"`
	Detail    string `json:"detail,omitempty"`
}

// Checker waits for first answers. Now and Sleep default to the real clock.
type Checker struct {
	Asker Asker
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error
}

// Wait asks the login page of svc until it answers, the timeout passes or ctx ends.
// access may be nil, then the root page is asked.
func (c *Checker) Wait(ctx context.Context, svc store.DesiredService, access *catalog.Access, installedAt time.Time, opts Options) Result {
	// ref: 3726227c5e19
	now, sleep := c.Now, c.Sleep
	if now == nil {
		now = time.Now
	}
	if sleep == nil {
		sleep = sleepContext
	}
	opts = opts.withDefaults()
	check := loginCheck(access)
	res := Result{Service: svc.Name, Path: check.Path, Status: NotChecked}
	if svc.Port == 0 {
		res.CheckedAt, res.Detail = now().UTC(), "the app has no port, so there is nothing to ask"
		return res
	}
	deadline := now().Add(opts.Timeout)
	for {
		rep := c.Asker.Run(ctx, svc, []store.SmokeCheck{check}, opts.AttemptTimeout, "")
		at := now()
		res.Attempts++
		res.CheckedAt, res.Code, res.LatencyMs = at.UTC(), 0, 0
		if len(rep.Results) > 0 {
			res.Code, res.LatencyMs = rep.Results[0].Code, rep.Results[0].LatencyMs
		}
		res.Detail = publicDetail(rep.Status, res.Code)
		if rep.Status != store.SmokePassed {
			// The report can name internal addresses, so only the log gets it.
			slog.InfoContext(ctx, "first answer not seen yet", "service", svc.Name, "detail", rep.Message)
		}
		switch rep.Status {
		case store.SmokePassed:
			res.Status = Answered
			res.TookMs = max(0, at.Sub(installedAt).Milliseconds())
			return res
		case store.SmokeFailed:
			res.Status = NotAnswering
		}
		// A later skip keeps an earlier failed answer: the app was asked once.
		if !at.Add(opts.Interval).Before(deadline) || sleep(ctx, opts.Interval) != nil {
			return res
		}
	}
}

// publicDetail never quotes a network error: it can carry an internal host or port.
func publicDetail(status string, code int) string {
	switch {
	case status == store.SmokePassed:
		return ""
	case status != store.SmokeFailed:
		return "the app could not be asked"
	case code != 0:
		return fmt.Sprintf("the app answered with status %d", code)
	}
	return "the app did not answer"
}

func (o Options) withDefaults() Options {
	if o.Timeout <= 0 {
		o.Timeout = defaultTimeout
	}
	if o.Interval <= 0 {
		o.Interval = defaultInterval
	}
	if o.AttemptTimeout <= 0 {
		o.AttemptTimeout = defaultAttemptTimeout
	}
	return o
}

// loginCheck asks the recorded login page, and the root page when that path is not usable.
func loginCheck(access *catalog.Access) store.SmokeCheck {
	path := ""
	if access != nil {
		path, _, _ = strings.Cut(access.Path, "#")
	}
	if path != "" {
		if out, err := deploysmoke.Normalize([]store.SmokeCheck{{Path: path, Status: answerStatus}}, 1); err == nil {
			return out[0]
		}
	}
	return store.SmokeCheck{Path: "/", Status: answerStatus}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
