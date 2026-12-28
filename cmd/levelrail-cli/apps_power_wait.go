package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// appStartFailedReasons are the conditions waiting cannot recover from.
var appStartFailedReasons = map[string]bool{
	"CrashLoopBackOff":         true,
	"Quarantined":              true,
	"StartupFailedSelfHealOff": true,
}

var appPowerWaitInterval = opWaitPollInterval

// appPowerState maps the Ready condition to waitForOperation's states. A stop
// is done once the reconciler reports it suspended, a start once Ready.
func appPowerState(conditions []apiclient.ConditionResource, stopping bool) string {
	// ref: fdfd214621ee
	for _, c := range conditions {
		if c.Type != "Ready" {
			continue
		}
		switch {
		case stopping && (c.Reason == "Suspended" || c.Reason == "RetainedDeployStopped"),
			!stopping && c.Status == "True":
			return "succeeded"
		case !stopping && appStartFailedReasons[c.Reason]:
			return "failed"
		}
		return "waiting on " + c.Reason
	}
	return "waiting"
}

// appPowerWait is apps start or stop with its --wait flags.
type appPowerWait struct {
	prog, verb string
	wait       *bool
	timeout    *string
}

// check rejects bad wait flags before anything is changed.
func (a appPowerWait) check(queued bool) error {
	if !*a.wait {
		return nil
	}
	if queued {
		return newValidationError("--wait cannot be used with --queue-while-offline: a queued change runs when the node returns")
	}
	_, err := parseOpTimeout(*a.timeout)
	return err
}

// finish blocks when --wait is set, then prints the result with show.
func (a appPowerWait) finish(client *apiclient.Client, resp apiclient.AppResource, jsonOut bool, of outputFlags, stdout, stderr io.Writer, show func()) int {
	code, state := exitOK, ""
	if *a.wait {
		timeout, err := parseOpTimeout(*a.timeout)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		state, code, err = waitForOperation(context.Background(), timeout, appPowerWaitInterval, "waiting",
			func(s string) string { return s },
			func(ctx context.Context) (string, bool, error) {
				status, err := client.GetAppStatus(ctx, resp.Name)
				if err != nil {
					return "", false, err
				}
				return appPowerState(status.Conditions, a.verb == "stop"), true, nil
			})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for %s of app %q: %w", a.verb, resp.Name, err))
		}
		if latest, err := client.GetApp(context.Background(), resp.Name); err == nil {
			resp = latest
		}
	}
	printed := writeResult(stdout, stderr, of, resp, show)
	switch {
	case printed != exitOK:
		return printed
	case code != exitOK:
		_, _ = fmt.Fprintf(stderr, "%s: %s of app %q did not finish: %s\n", a.prog, a.verb, resp.Name, waitedStatus(state, code))
	}
	return code
}
