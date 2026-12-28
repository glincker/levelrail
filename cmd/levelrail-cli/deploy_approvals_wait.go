package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runDeployApprovalsWait(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 960ad9ca3006
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "deploy-approvals wait", "print the final approval as JSON to stdout and nothing else", stderr)
	timeout := fs.Duration("timeout", 0, "give up after this long (default: wait until decided or expired)")
	interval := fs.Duration("interval", 2*time.Second, "poll period")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s deploy-approvals wait <id> [--timeout D] [--interval D] [flags]\n\nExit %d approved, %d rejected or expired, %d still pending at the timeout.\n\nFlags:\n", prog, exitOK, exitDeployFailed, exitDeployTimeout)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "deploy-approvals wait", "approval id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	a, settled, err := client.WaitForDeployApproval(context.Background(), id, apiclient.WaitOptions{Interval: *interval, Window: *timeout})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for deploy approval %q: %w", id, err))
	}
	if code := writeResult(stdout, stderr, of, a, func() { printDeployApprovalHuman(stdout, a) }); code != exitOK {
		return code
	}
	switch {
	case !settled:
		return exitDeployTimeout
	case a.Status != "approved":
		return exitDeployFailed
	}
	return exitOK
}
