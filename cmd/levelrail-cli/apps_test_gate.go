package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsTestGate implements "apps test-gate <name>": preview by default,
// --apply stores the pipeline, opens a pull request or turns on the gate.
func runAppsTestGate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0ecceaa1ef1d
	var apply, digest string
	var gate bool
	name := ""
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		name, args = args[0], args[1:]
	}
	c, code, ok := parseBuildsCall(prog, "apps test-gate", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&apply, "apply", "", "store, pull_request or gate (default: preview only)")
		fs.StringVar(&digest, "digest", "", "digest from the preview you reviewed (default: apply the current suggestion)")
		fs.BoolVar(&gate, "gate", false, "with --apply store, also make deploys wait for the test")
	})
	if !ok {
		return code
	}
	if name == "" && len(c.rest) == 1 {
		name = c.rest[0]
	}
	if name == "" {
		return usageError(stderr, prog, "apps test-gate takes an app name")
	}
	res, err := c.client.GetTestGate(bg(), name)
	if err == nil && apply != "" {
		if digest == "" {
			digest = res.Digest
		}
		res, err = c.client.ApplyTestGate(bg(), name, apiclient.TestGateRequest{Mode: apply, Gate: gate, Digest: digest})
	}
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("apps test-gate: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, res, func() {
		if !res.Detected {
			_, _ = fmt.Fprintf(stdout, "no suggestion: %s\n", res.Reason)
		} else {
			_, _ = fmt.Fprintf(stdout, "%s tests found in %s, %s:\n\n%s\n", res.Plan.Ecosystem, res.Plan.Evidence, res.Path, res.YAML)
		}
		_, _ = fmt.Fprintf(stdout, "pipeline stored: %t, deploys wait for it: %t\n", res.Exists, res.Gated)
		if !res.GateAvailable && res.GateReason != "" {
			_, _ = fmt.Fprintf(stdout, "gate unavailable: %s\n", res.GateReason)
		}
		if res.PullRequest != nil {
			_, _ = fmt.Fprintf(stdout, "pull request: %s\n", res.PullRequest.URL)
		}
	})
}
