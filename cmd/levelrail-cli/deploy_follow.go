package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const envDeployFollowTimeout = "APP_DEPLOY_FOLLOW_TIMEOUT"

type deployFollowFlags struct {
	wait    bool
	timeout string
}

func (f *deployFollowFlags) register(fs *flag.FlagSet) {
	// ref: 9a1aa3d220d8
	fs.BoolVar(&f.wait, "wait", false, "follow the deploy; exit 6 timed out, 7 not healthy")
	fs.StringVar(&f.timeout, "timeout", "", "with --wait, give up after this long (default "+envDeployFollowTimeout+", then 10m)")
}

func (f deployFollowFlags) window(lookupEnv func(string) (string, bool)) (time.Duration, error) {
	if f.timeout == "" {
		return envDurationOr(lookupEnv, envDeployFollowTimeout, 10*time.Minute), nil
	}
	return parseOpTimeout(f.timeout)
}

// followDeploy waits on one deploy attempt, so an older or newer deploy never decides the exit code.
func followDeploy(client *apiclient.Client, prog, app, deployID string, timeout time.Duration, of outputFlags, stdout, stderr io.Writer, jsonOut bool) int {
	res, err := client.WaitForDeploy(context.Background(), app, deployID, apiclient.WaitOptions{Window: timeout})
	if err != nil && !errors.Is(err, context.Canceled) {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for deploy %s of app %q: %w", deployID, app, err))
	}
	out := deploysWaitResult{App: app, DeployID: deployID, Status: res.Deploy.Outcome, Failure: res.Deploy.Failure, Deploy: res.Deploy}
	if !res.Done {
		out.Status = "timeout"
	}
	code := writeResult(stdout, stderr, of, out, func() { printDeploysWaitHuman(stdout, out, timeout.String()) })
	switch {
	case code != exitOK:
		return code
	case !res.Done:
		_, _ = fmt.Fprintf(stderr, "%s: deploy %s is still running; follow it with \"%s apps deploys wait %s\"\n", prog, deployID, prog, app)
		return exitDeployTimeout
	case out.Status == apiclient.DeployOutcomeHealthy:
		return exitOK
	}
	_, _ = fmt.Fprintf(stderr, "%s: deploy %s of %q did not succeed; logs: %s apps deploys logs %s %s\n", prog, deployID, app, prog, app, deployID)
	return exitDeployNotHealthy
}

func deployAttemptIDs(ctx context.Context, client *apiclient.Client, app string) (map[string]bool, error) {
	attempts, _, err := client.ListDeployAttemptsPage(ctx, app, apiclient.DeployAttemptFilter{Limit: deployPollPage})
	if err != nil {
		return nil, fmt.Errorf("list deploys of app %q: %w", app, err)
	}
	ids := make(map[string]bool, len(attempts))
	for _, a := range attempts {
		ids[a.ID] = true
	}
	return ids, nil
}

// awaitNewAttempt finds the attempt a retry created, since the retry call returns no id.
// It returns "" when none appeared in time, as when the deploy is held for approval.
func awaitNewAttempt(ctx context.Context, client *apiclient.Client, app string, known map[string]bool, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	guard := newPollGuard()
	for {
		attempts, _, err := client.ListDeployAttemptsPage(ctx, app, apiclient.DeployAttemptFilter{Limit: deployPollPage})
		switch {
		case err == nil:
			guard.ok()
			for _, a := range attempts {
				if !known[a.ID] {
					return a.ID, nil
				}
			}
		case ctx.Err() != nil:
			return "", nil
		default:
			if stop := guard.failed(err); stop != nil {
				return "", fmt.Errorf("list deploys of app %q: %w", app, stop)
			}
		}
		select {
		case <-ctx.Done():
			return "", nil
		case <-time.After(opWaitPollInterval):
		}
	}
}
