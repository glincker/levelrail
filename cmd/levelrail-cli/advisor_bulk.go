package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/resourceadvisor"
)

// advisorKinds maps the --kind flag to the finding kind it selects.
var advisorKinds = map[string]resourceadvisor.Kind{"idle": resourceadvisor.KindIdleApp, "idle-database": resourceadvisor.KindIdleDatabase}

type advisorBulkEntry struct {
	FindingID string `json:"finding_id"`
	Resource  string `json:"resource"`
	Applied   bool   `json:"applied"`
	Error     string `json:"error,omitempty"`
	Blocked   string `json:"blocked,omitempty"`
}

// sleepIdleDatabase previews or sleeps one database; a blocked one is reported, not attempted.
func sleepIdleDatabase(ctx context.Context, c *Client, name string, yes bool, e *advisorBulkEntry) error {
	state, err := c.GetDatabaseSleep(ctx, name)
	if err != nil {
		return fmt.Errorf("get sleep state: %w", err)
	}
	switch {
	case state.Sleeping:
		e.Blocked = "already asleep"
	case !state.Eligible:
		why := make([]string, 0, len(state.Blockers))
		for _, b := range state.Blockers {
			why = append(why, b.Detail)
		}
		e.Blocked = "cannot sleep: " + strings.Join(why, "; ")
	case yes:
		if _, err := c.SleepDatabase(ctx, name); err != nil {
			return fmt.Errorf("sleep: %w", err)
		}
		e.Applied = true
	}
	return nil
}

// runAdvisorApplyAll previews or applies every appliable finding of one kind.
func runAdvisorApplyAll(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "advisor apply", "print the result as JSON to stdout and nothing else", stderr)
	yes := fs.Bool("yes", false, "apply the changes; without it only the list is shown")
	fs.Bool("all", false, "apply every matching finding")
	kind := fs.String("kind", "", "which findings to apply: idle or idle-database")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	want, known := advisorKinds[*kind]
	if !known {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("--all needs --kind idle or idle-database"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	list, err := client.ListAdvisorFindings(context.Background(), apiclient.AdvisorFindingQuery{})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list advisor findings: %w", err))
	}
	var out []advisorBulkEntry
	failed := false
	for _, f := range list.Findings {
		database := want == resourceadvisor.KindIdleDatabase
		// A database finding is a manual action, so it is slept directly rather than applied.
		if f.Kind != want || (!database && (!f.Appliable || !f.CanApply)) {
			continue
		}
		e := advisorBulkEntry{FindingID: f.ID, Resource: f.Resource.String()}
		if database {
			if err := sleepIdleDatabase(context.Background(), client, f.Resource.Name, *yes, &e); err != nil {
				e.Error, failed = err.Error(), true
			}
			out = append(out, e)
			continue
		}
		var value int64
		if f.Action != nil {
			value = f.Action.Value
		}
		res, err := client.ApplyAdvisorFinding(context.Background(), f.ID, *yes, value)
		if err != nil {
			e.Error, failed = err.Error(), true
		} else {
			e.Applied = res.Applied
		}
		out = append(out, e)
	}
	code := writeResult(stdout, stderr, of, out, func() {
		done, would := "sleep when idle enabled", "would enable sleep when idle"
		if want == resourceadvisor.KindIdleDatabase {
			done, would = "put to sleep", "would put to sleep"
		}
		for _, e := range out {
			switch {
			case e.Blocked != "":
				_, _ = fmt.Fprintf(stdout, "%s: skipped, %s\n", e.Resource, e.Blocked)
			case e.Error != "":
				_, _ = fmt.Fprintf(stdout, "%s: failed: %s\n", e.Resource, e.Error)
			case e.Applied:
				_, _ = fmt.Fprintf(stdout, "%s: %s\n", e.Resource, done)
			default:
				_, _ = fmt.Fprintf(stdout, "%s: %s\n", e.Resource, would)
			}
		}
		switch {
		case len(out) == 0:
			_, _ = fmt.Fprintln(stdout, "no idle findings to apply")
		case !*yes:
			_, _ = fmt.Fprintln(stdout, "preview only, nothing changed. Run again with --yes to apply.")
		}
	})
	if failed && code == exitOK {
		return exitAPIError
	}
	return code
}
