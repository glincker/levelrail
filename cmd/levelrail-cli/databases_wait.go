package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// databaseFailedReasons are the conditions waiting cannot recover from.
var databaseFailedReasons = map[string]bool{
	"CrashLoop":                      true,
	"VanishedAfterStart":             true,
	"CredentialsNotConfigured":       true,
	"UnauthenticatedExposureRefused": true,
	"UnknownEngine":                  true,
}

var databaseWaitInterval = opWaitPollInterval

// databaseState maps the Ready condition to waitForOperation's states. A stop
// is done once the reconciler reports Suspended, start and restart once Ready.
func databaseState(conditions []apiclient.ConditionResource, stopping bool) string {
	// ref: 6468a328b960
	for _, c := range conditions {
		if c.Type != "Ready" {
			continue
		}
		switch {
		case stopping && c.Reason == "Suspended", !stopping && c.Status == "True":
			return "succeeded"
		case !stopping && databaseFailedReasons[c.Reason]:
			return "failed"
		}
		return "waiting on " + c.Reason
	}
	return "waiting"
}

// databaseAction is one of stop, start or restart with its --wait flags.
type databaseAction struct {
	prog, verb string
	wait       *bool
	timeout    *string
}

// finish prints the action's result, after waiting for it when --wait is set.
func (a databaseAction) finish(client *apiclient.Client, resp apiclient.DatabaseResource, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	code, state := exitOK, ""
	if *a.wait {
		timeout, err := parseOpTimeout(*a.timeout)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		state, code, err = waitForOperation(context.Background(), timeout, databaseWaitInterval, "waiting",
			func(s string) string { return s },
			func(ctx context.Context) (string, bool, error) {
				conditions, err := client.GetDatabaseStatus(ctx, resp.Name)
				if err != nil {
					return "", false, err
				}
				return databaseState(conditions, a.verb == "stop"), true, nil
			})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for %s of database %q: %w", a.verb, resp.Name, err))
		}
		if latest, err := client.GetDatabase(context.Background(), resp.Name); err == nil {
			resp = latest
		}
	}
	printed := writeScheduledTaskResult(stdout, stderr, of, resp, func() {
		if !*a.wait {
			_, _ = fmt.Fprintf(stderr, "database %q %s requested; reconcile is asynchronous\n", resp.Name, a.verb)
		}
		printDatabaseHuman(stdout, resp)
	})
	switch {
	case printed != exitOK:
		return printed
	case code != exitOK:
		_, _ = fmt.Fprintf(stderr, "%s: %s of database %q did not finish: %s\n", a.prog, a.verb, resp.Name, waitedStatus(state, code))
	}
	return code
}

// checkTimeout rejects a bad --timeout before anything is changed.
func (a databaseAction) checkTimeout() error {
	if !*a.wait {
		return nil
	}
	_, err := parseOpTimeout(*a.timeout)
	return err
}
