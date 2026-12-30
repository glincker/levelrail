package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runUpgradeAttemptAction implements "upgrade retry|rollback|cancel <attempt>".
func runUpgradeAttemptAction(prog, action string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	id := ""
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		id, args = args[0], args[1:]
	}
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "upgrade "+action, "print the result as JSON to stdout and nothing else", stderr)
	skipCheck := new(bool)
	if action == "retry" {
		skipCheck = fs.Bool("skip-restore-check", false, "after a failed restore check: still back up, but do not test-restore it")
	}
	yes := new(bool)
	if action == "rollback" {
		yes = fs.Bool("yes", false, "confirm putting the pre-upgrade restore point back")
	}
	wait, timeout := new(bool), new(string)
	if action != "cancel" {
		wait, timeout = opWaitFlags(fs, "upgrade attempt")
	}
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s upgrade retry <attempt>\n  %s upgrade rollback <attempt> --yes\n  %s upgrade cancel <attempt>\n\ncancel stops a running upgrade that has not started applying the release. retry runs the failed upgrade again against the same release. rollback restores the pre-upgrade\nrestore point taken for the attempt and needs --yes. Find attempt ids with: %s upgrade --attempts\n\nFlags:\n", prog, prog, prog, prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if id == "" {
		return reportError(stdout, stderr, jsonOut, errors.New("usage: upgrade "+action+" <attempt>"))
	}
	if action == "rollback" && !*yes {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rolling back attempt %s puts its pre-upgrade restore point back, which replaces the running release and, if the database was migrated since, discards the changes made since; re-run with --yes to confirm: %s upgrade rollback %s --yes", id, prog, id))
	}
	limit, err := opWaitLimit(wait, timeout)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	// Without the earlier ids the new attempt cannot be told apart, so fail before starting anything.
	before := map[string]bool{}
	if limit > 0 {
		prior, err := client.ListSelfUpgradeAttempts(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list upgrade attempts before %s: %w", action, err))
		}
		for _, a := range prior.Attempts {
			before[a.ID] = true
		}
	}
	if action == "cancel" {
		res, err := client.CancelSelfUpgradeAttempt(ctx, id)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("cancel %s: %w", id, err))
		}
		return renderUpgradeResult(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintf(stdout, "cancelling upgrade attempt %s; check it with: %s upgrade status\n", res.AttemptID, prog)
		})
	}
	if action == "retry" {
		retry := client.RetrySelfUpgradeAttempt
		if *skipCheck {
			retry = client.RetrySelfUpgradeAttemptSkipRestoreCheck
		}
		started, err := retry(ctx, id)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("retry %s: %w", id, err))
		}
		if limit > 0 {
			return waitUpgradeAttempt(client, limit, before, started.TargetVersion, "succeeded", prog, jsonOut, of, stdout, stderr)
		}
		return renderUpgradeResult(stdout, stderr, of, started, func() {
			_, _ = fmt.Fprintf(stdout, "retrying the upgrade to %s on the host; follow it with: %s upgrade --attempts\n", started.TargetVersion, prog)
		})
	}
	started, err := client.RollbackSelfUpgradeAttempt(ctx, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rollback %s: %w", id, err))
	}
	if limit > 0 {
		// A finished restore is recorded as its own attempt ending rolled_back.
		return waitUpgradeAttempt(client, limit, before, started.Version, "rolled_back", prog, jsonOut, of, stdout, stderr)
	}
	return renderUpgradeResult(stdout, stderr, of, started, func() {
		_, _ = fmt.Fprintf(stdout, "restoring %s (%s) on the host; follow it with: %s upgrade --attempts\n", started.RestorePoint, started.Version, prog)
	})
}

// waitUpgradeAttempt follows the attempt that appeared after before and targets
// version. Errors are retried until the timeout because the control plane restarts.
func waitUpgradeAttempt(client *Client, limit time.Duration, before map[string]bool, version, success, prog string, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	status := func(a apiclient.SelfUpgradeAttempt) string {
		switch a.Outcome {
		case "", "running":
			return "running"
		case success:
			return "succeeded"
		}
		return "failed"
	}
	fetch := func(ctx context.Context) (apiclient.SelfUpgradeAttempt, bool, error) {
		list, err := client.ListSelfUpgradeAttempts(ctx)
		if err != nil {
			return apiclient.SelfUpgradeAttempt{}, false, nil
		}
		for _, a := range list.Attempts {
			if !before[a.ID] && a.ToVersion == version {
				return a, true, nil
			}
		}
		return apiclient.SelfUpgradeAttempt{}, false, nil
	}
	final, code, err := waitForOperation(context.Background(), limit, opWaitPollInterval, apiclient.SelfUpgradeAttempt{}, status, fetch)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if final.ID == "" {
		_ = reportError(stdout, stderr, jsonOut, fmt.Errorf("timed out before the attempt for %s was seen; check: %s upgrade --attempts", version, prog))
		return exitDeployTimeout
	}
	if rc := renderUpgradeResult(stdout, stderr, of, final, func() {
		printUpgradeAttempt(stdout, final)
		if code == exitDeployTimeout {
			_, _ = fmt.Fprintf(stdout, "timed out while %s; check: %s upgrade --attempts\n", final.Outcome, prog)
		}
	}); rc != exitOK {
		return rc
	}
	return code
}
