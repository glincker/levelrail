package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsOfficeHoursUsage(prog string) string {
	// ref: a6bc0ae9718a
	return fmt.Sprintf(`Usage:
  %[1]s apps office-hours <app-name> [flags]
  %[1]s apps office-hours <app-name> --stop EXPR --start EXPR [--timezone ZONE] [flags]
  %[1]s apps office-hours <app-name> --clear [flags]

Stops the app on one schedule and starts it on another, for example
off at night and back each morning. EXPR is a 5 field cron
("0 19 * * 1-5") or "@every 24h". A stop or start is skipped, never
forced, for a protected environment, a deploy freeze, a running deploy
or a disruption budget. Without a schedule nothing runs.

Flags:
  --stop string           cron expression for the stop
  --start string          cron expression for the start
  --timezone string       IANA zone for the cron schedules (default UTC)
  --clear                 remove both schedules
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read
  --json                  print the result as JSON to stdout, nothing else
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

type officeHoursResult struct {
	App   string                       `json:"app"`
	Stop  apiclient.AppRestartSchedule `json:"stop"`
	Start apiclient.AppRestartSchedule `json:"start"`
}

// runAppsOfficeHours implements "apps office-hours".
func runAppsOfficeHours(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps office-hours"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var stop, start, timezone string
	var clearFlag bool
	fs.StringVar(&stop, "stop", "", "cron expression for the stop")
	fs.StringVar(&start, "start", "", "cron expression for the start")
	fs.StringVar(&timezone, "timezone", "", "IANA zone for the cron schedules")
	fs.BoolVar(&clearFlag, "clear", false, "remove both schedules")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsOfficeHoursUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	stop, start = strings.TrimSpace(stop), strings.TrimSpace(start)
	if clearFlag && (stop != "" || start != "" || timezone != "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s: --clear cannot be combined with --stop, --start or --timezone", label))
	}
	if (stop == "") != (start == "") && !clearFlag {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s: set --stop and --start together", label))
	}
	if timezone != "" && stop == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s: --timezone needs --stop and --start", label))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := applyOfficeHours(context.Background(), client, name, stop, start, timezone, flagWasSet(fs, "timezone"), clearFlag)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if res.Stop.Schedule == nil && res.Start.Schedule == nil {
			_, _ = fmt.Fprintf(stdout, "app %q has no office hours\n", name)
			return
		}
		if s := res.Stop.Schedule; s != nil {
			_, _ = fmt.Fprintf(stdout, "app %q stops on %q (%s), next at %s\n", name, s.Schedule, s.Timezone, s.NextRunAt)
		}
		if s := res.Start.Schedule; s != nil {
			_, _ = fmt.Fprintf(stdout, "app %q starts on %q (%s), next at %s\n", name, s.Schedule, s.Timezone, s.NextRunAt)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func applyOfficeHours(ctx context.Context, c *apiclient.Client, name, stop, start, tz string, tzSet, clearAll bool) (officeHoursResult, error) {
	out := officeHoursResult{App: name}
	var err error
	switch {
	case clearAll:
		if out.Stop, err = c.ClearAppScheduleAction(ctx, name, "stop"); err != nil {
			return out, err
		}
		out.Start, err = c.ClearAppScheduleAction(ctx, name, "start")
	case stop != "":
		// An omitted timezone keeps the stored one; --timezone "" asks for UTC.
		if !tzSet {
			cur, gerr := c.GetAppScheduleAction(ctx, name, "stop")
			if gerr != nil && !isAPINotFound(gerr) {
				return out, fmt.Errorf("read office hours: %w", gerr)
			}
			if cur.Schedule != nil {
				tz = cur.Schedule.Timezone
			}
		}
		if out.Stop, err = c.SetAppScheduleAction(ctx, name, "stop", stop, tz); err != nil {
			return out, err
		}
		out.Start, err = c.SetAppScheduleAction(ctx, name, "start", start, tz)
	default:
		if out.Stop, err = c.GetAppScheduleAction(ctx, name, "stop"); err != nil {
			return out, err
		}
		out.Start, err = c.GetAppScheduleAction(ctx, name, "start")
	}
	return out, err
}
