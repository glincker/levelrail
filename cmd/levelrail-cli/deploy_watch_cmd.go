package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	envWatchTimeout     = "APP_DEPLOY_WATCH_TIMEOUT"
	envWatchFailTail    = "APP_DEPLOY_WATCH_FAIL_TAIL"
	envWatchBackoffBase = "APP_DEPLOY_WATCH_BACKOFF_BASE"
	envWatchBackoffMax  = "APP_DEPLOY_WATCH_BACKOFF_MAX"
	envWatchRetries     = "APP_DEPLOY_WATCH_RETRIES"
	envWatchWidth       = "COLUMNS"

	defaultWatchTimeout     = "30m"
	defaultWatchFailTail    = 15
	defaultWatchBackoffBase = "1s"
	defaultWatchBackoffMax  = "30s"
	defaultWatchRetries     = 8
	defaultWatchWidth       = 100
)

// deployWatchOpts rides on the upload result so finishUploadDeploy can switch to the live view.
type deployWatchOpts struct {
	timeoutFlag string
	// notify asks for a bell and a desktop notice when the watch ends.
	notify bool
}

func watchEnvDuration(lookupEnv func(string) (string, bool), key, def string) (time.Duration, error) {
	v, ok := lookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		v = def
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil || d <= 0 {
		return 0, newValidationError("%s must be a positive duration, got %q", key, v)
	}
	return d, nil
}

func watchEnvInt(lookupEnv func(string) (string, bool), key string, def int) (int, error) {
	v, ok := lookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 0 {
		return 0, newValidationError("%s must be a non-negative number, got %q", key, v)
	}
	return n, nil
}

// newWatchConfig reads every threshold from the environment; timeoutFlag overrides the default when set.
func newWatchConfig(prog string, timeoutFlag string, out, errW io.Writer, jsonOut bool, lookupEnv func(string) (string, bool)) (watchConfig, error) {
	cfg := watchConfig{Prog: prog, Out: out, Err: errW, JSON: jsonOut}
	var err error
	if timeoutFlag != "" {
		if cfg.Timeout, err = parseDurationOrZero(timeoutFlag); err != nil || cfg.Timeout <= 0 {
			return cfg, newValidationError("--watch-timeout must be a positive duration, got %q", timeoutFlag)
		}
	} else if cfg.Timeout, err = watchEnvDuration(lookupEnv, envWatchTimeout, defaultWatchTimeout); err != nil {
		return cfg, err
	}
	if cfg.BackoffBase, err = watchEnvDuration(lookupEnv, envWatchBackoffBase, defaultWatchBackoffBase); err != nil {
		return cfg, err
	}
	if cfg.BackoffMax, err = watchEnvDuration(lookupEnv, envWatchBackoffMax, defaultWatchBackoffMax); err != nil {
		return cfg, err
	}
	if cfg.FailTail, err = watchEnvInt(lookupEnv, envWatchFailTail, defaultWatchFailTail); err != nil {
		return cfg, err
	}
	if cfg.Retries, err = watchEnvInt(lookupEnv, envWatchRetries, defaultWatchRetries); err != nil {
		return cfg, err
	}
	if cfg.Width, err = watchEnvInt(lookupEnv, envWatchWidth, defaultWatchWidth); err != nil || cfg.Width == 0 {
		cfg.Width = defaultWatchWidth
		err = nil
	}
	term, _ := lookupEnv("TERM")
	cfg.TTY = !jsonOut && !ciMode && term != "dumb" && stdoutIsTerminal(errW)
	return cfg, err
}

// clientWatchSource adapts the generated API client to watchSource.
type clientWatchSource struct{ c *Client }

func (s clientWatchSource) Stream(ctx context.Context, id string, onMsg func(apiclient.DeployEventMessage) error) error {
	return s.c.StreamDeployEventTimeline(ctx, id, onMsg)
}

// Result reads the settled attempt once, so the verdict block carries the server's own failure text.
func (s clientWatchSource) Result(ctx context.Context, app, id string) (watchResult, error) {
	var res watchResult
	if app == "" {
		return res, fmt.Errorf("the server did not name the app for deploy %s", id)
	}
	w, err := s.c.WaitForDeploy(ctx, app, id, apiclient.WaitOptions{Interval: time.Second, Window: 5 * time.Second})
	if err != nil {
		return res, err
	}
	d := w.Deploy
	res.App, res.DeployID, res.Status, res.Failure, res.Error = app, d.ID, d.Outcome, d.Failure, d.Error
	res.Started = d.StartedAt
	if d.FinishedAt != nil {
		res.Finished = *d.FinishedAt
	}
	if d.CommitSHA != "" {
		res.Version = shortWatchID(d.CommitSHA)
		res.Changed = sanitizeServerText(d.CommitMessage)
	} else {
		res.Version = sanitizeServerText(d.Image)
	}
	if a, aerr := s.c.GetApp(ctx, app); aerr == nil {
		if u := publicURL(ctx, s.c, a); u != "" {
			res.URLs = []string{u}
		}
	}
	return res, nil
}

// runWatchedDeploy follows a deploy with Ctrl-C detaching, prints the URL on stdout for scripts and returns the exit code.
func runWatchedDeploy(ctx context.Context, client *Client, prog, id string, opts deployWatchOpts, stdout, stderr io.Writer, jsonOut bool, lookupEnv func(string) (string, bool)) int {
	out := stderr
	if jsonOut {
		out = stdout
	}
	cfg, err := newWatchConfig(prog, opts.timeoutFlag, out, stderr, jsonOut, lookupEnv)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	var notifier *finishNotifier
	if opts.notify {
		if notifier, err = newFinishNotifier(stderr, lookupEnv); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	res := runDeployWatch(sigCtx, cfg, clientWatchSource{c: client}, id)
	if res.Code == exitOK && !jsonOut && len(res.Result.URLs) > 0 {
		_, _ = fmt.Fprintln(stdout, res.Result.URLs[0])
	}
	if notifier != nil {
		notifier.notify(res, id)
	}
	return res.Code
}
