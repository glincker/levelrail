package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsScheduledTasksRuns(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: d220f3c59bcc
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps scheduled-tasks runs", "print the runs as JSON to stdout and nothing else", stderr)
	status := fs.String("status", "", "only runs with this status, e.g. failed")
	grep := fs.String("grep", "", "only runs whose stored output contains this text (needs read_sensitive; scans the newest runs)")
	since := fs.String("since", "", "only runs started after this time: RFC3339, YYYY-MM-DD or an age like 7d")
	until := fs.String("until", "", "only runs started before this time (same formats)")
	limit := fs.Int("limit", 0, "most runs to show (default: server default)")
	appName, id, code, ok := parseAppAndTaskID(fs, args, stderr, prog, "apps scheduled-tasks runs")
	if !ok {
		return code
	}
	format, ferr := resolveOutputFormat(*jsonOutP, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	client := apiClientFromFlags(prog, *apiURLFlagP, *tokenFlagP, *profileFlagP, lookupEnv)
	runs, err := client.SearchJobRuns(context.Background(), appName, id, apiclient.JobRunSearch{Status: *status, Grep: *grep, Since: *since, Until: *until, Limit: *limit})
	if err != nil {
		return reportError(stdout, stderr, *jsonOutP, fmt.Errorf("list runs of %q: %w", id, err))
	}
	return writeResult(stdout, stderr, outputFlags{format, *queryFlagP}, runs, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "RUN\tSTATUS\tSTARTED\tEXIT")
		for _, r := range runs {
			exit := "-"
			if r.ExitCode != nil {
				exit = fmt.Sprint(*r.ExitCode)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.ID, r.Status, r.StartedAt.Format(time.RFC3339), exit)
		}
		_ = tw.Flush()
		newest := -1
		for i, r := range runs {
			if slices.Contains(jobRFFailedStatuses, string(r.Status)) && (newest < 0 || r.StartedAt.After(runs[newest].StartedAt)) {
				newest = i
			}
		}
		if newest >= 0 {
			_, _ = fmt.Fprintf(stdout, "\nread why it failed: %s jobs logs %s %s --run %s\n", prog, appName, id, sanitizeServerText(runs[newest].ID))
		}
	})
}

type rerunCall func(c *Client, ctx context.Context, app, id, runID string, req apiclient.JobRerunRequest) (map[string]any, error)

func runAppsScheduledTasksRerun(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runRunRerun(prog, "apps scheduled-tasks rerun", (*Client).RerunScheduledTaskRun, args, stdout, stderr, lookupEnv)
}

func runRunRerun(prog, label string, call rerunCall, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the started job as JSON to stdout and nothing else", stderr)
	cmdFlag := fs.String("command", "", "replace the command for this run (split on spaces; or put argv after --)")
	var envFlag repeatedFlag
	fs.Var(&envFlag, "env", "set a variable for this run only, as KEY=VALUE (repeatable); the job is not changed")
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	rest := fs.Args()
	if len(rest) < 3 {
		return usageError(stderr, prog, fmt.Sprintf("%s requires an app name, a job id and a run id", label))
	}
	leading, command := rest[:3], rest[3:]
	if len(command) == 0 {
		command = strings.Fields(*cmdFlag)
	}
	format, ferr := resolveOutputFormat(*jsonOutP, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	var env map[string]string
	for i, pair := range envFlag {
		key, value, found := strings.Cut(pair, "=")
		if !found || key == "" {
			// The entry is not echoed: it may be a value.
			return usageError(stderr, prog, fmt.Sprintf("%s: --env number %d is not KEY=VALUE", label, i+1))
		}
		if env == nil {
			env = map[string]string{}
		}
		env[key] = value
	}
	client := apiClientFromFlags(prog, *apiURLFlagP, *tokenFlagP, *profileFlagP, lookupEnv)
	started, err := call(client, context.Background(), leading[0], leading[1], leading[2], apiclient.JobRerunRequest{Command: command, Env: env})
	if err != nil {
		return reportError(stdout, stderr, *jsonOutP, fmt.Errorf("rerun %q: %w", leading[2], err))
	}
	return writeResult(stdout, stderr, outputFlags{format, *queryFlagP}, started, func() {
		_, _ = fmt.Fprintf(stdout, "re-run started as one-off job %v\n", started["id"])
	})
}
