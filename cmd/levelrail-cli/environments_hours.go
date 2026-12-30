package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// envHoursScheduleName is shared with the dashboard card so both edit the same schedule.
func envHoursScheduleName(envID string) string { return "hours-" + envID }

type envHoursResult struct {
	Environment string                   `json:"environment"`
	Apps        []string                 `json:"apps"`
	Databases   []string                 `json:"databases"`
	Schedule    *apiclient.SleepSchedule `json:"schedule,omitempty"`
	DryRun      bool                     `json:"dry_run,omitempty"`
}

type envHoursFlags struct {
	sleep, wake, timezone string
	clear, dryRun         bool
}

func environmentsHoursUsage(prog string) string {
	// ref: c11d20a40b5b
	return fmt.Sprintf(`Usage:
  %[1]s environments hours <environment> [flags]                                       show the schedule and what it covers
  %[1]s environments hours <environment> --sleep CRON --wake CRON [--timezone ZONE] [--dry-run]
  %[1]s environments hours <environment> --clear

Sleeps every app and database of an environment on one schedule and wakes
them on another. The schedule holds the members at the time you set it: run
the command again after adding an app. Protected environments and anything
that cannot sleep safely are skipped when the schedule runs.

Flags:
  --sleep string      cron expression to sleep on, such as "0 19 * * 1-5"
  --wake string       cron expression to wake on
  --timezone string   IANA zone for both (default UTC)
  --dry-run           list what would be covered and change nothing
  --clear             delete the schedule
  --token string      API token (default: %[2]s env var, then the credentials file)
  --api-url string    control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string    named credentials profile to read
  --json              print the result as JSON to stdout, nothing else
  -h, --help          show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runEnvironmentsHours(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "environments hours"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var f envHoursFlags
	fs.StringVar(&f.sleep, "sleep", "", "cron expression to sleep on"+scheduleWordsHelp)
	fs.StringVar(&f.wake, "wake", "", "cron expression to wake on"+scheduleWordsHelp)
	fs.StringVar(&f.timezone, "timezone", "", "IANA zone for both")
	fs.BoolVar(&f.clear, "clear", false, "delete the schedule")
	fs.BoolVar(&f.dryRun, "dry-run", false, "list what would be covered and change nothing")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, environmentsHoursUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	env, ok := requireOneArg(fs, stderr, prog, label, "environment id or name")
	if !ok {
		return exitUsage
	}
	f.sleep, f.wake = strings.TrimSpace(f.sleep), strings.TrimSpace(f.wake)
	setting := f.sleep != "" || f.wake != ""
	if f.clear && (setting || f.timezone != "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s: --clear cannot be combined with --sleep, --wake or --timezone", label))
	}
	if f.timezone != "" && !setting {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s: --timezone needs --sleep or --wake", label))
	}
	sleepWords, werr := scheduleFromWords("sleep", &f.sleep)
	if werr != nil {
		return reportError(stdout, stderr, jsonOut, werr)
	}
	wakeWords, werr := scheduleFromWords("wake", &f.wake)
	if werr != nil {
		return reportError(stdout, stderr, jsonOut, werr)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := applyEnvHours(context.Background(), client, env, f)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, env, err))
	}
	zone := f.timezone
	if res.Schedule != nil {
		zone = res.Schedule.Timezone
	}
	sleepWords.print(stderr, zone)
	wakeWords.print(stderr, zone)
	return writeResult(stdout, stderr, of, res, func() { printEnvHours(stdout, res) })
}

// resolveEnvironmentID matches an id first, then a name that only one environment has.
func resolveEnvironmentID(ctx context.Context, c *apiclient.Client, ref string) (string, error) {
	envs, err := c.ListAllEnvironments(ctx)
	if err != nil {
		return "", fmt.Errorf("list environments: %w", err)
	}
	var named []string
	for _, e := range envs {
		if e.ID == ref {
			return e.ID, nil
		}
		if strings.EqualFold(e.Name, ref) {
			named = append(named, e.ID)
		}
	}
	if len(named) != 1 {
		return "", newValidationError("environment %q matches %d environments; pass an id from \"environments list\"", ref, len(named))
	}
	return named[0], nil
}

func applyEnvHours(ctx context.Context, c *apiclient.Client, ref string, f envHoursFlags) (envHoursResult, error) {
	id, err := resolveEnvironmentID(ctx, c, ref)
	if err != nil {
		return envHoursResult{}, err
	}
	out := envHoursResult{Environment: id, Apps: []string{}, Databases: []string{}, DryRun: f.dryRun}
	apps, err := c.ListAppsInEnvironment(ctx, id)
	if err != nil {
		return out, fmt.Errorf("list apps: %w", err)
	}
	for _, a := range apps {
		out.Apps = append(out.Apps, a.Name)
	}
	dbs, err := c.ListDatabasesInEnvironment(ctx, id)
	if err != nil {
		return out, fmt.Errorf("list databases: %w", err)
	}
	for _, d := range dbs {
		out.Databases = append(out.Databases, d.Name)
	}
	slices.Sort(out.Apps)
	slices.Sort(out.Databases)

	schedules, err := c.ListSleepSchedules(ctx)
	if err != nil {
		return out, fmt.Errorf("list sleep schedules: %w", err)
	}
	for i := range schedules {
		if schedules[i].Name == envHoursScheduleName(id) {
			out.Schedule = &schedules[i]
			break
		}
	}
	setting := f.sleep != "" || f.wake != ""
	switch {
	case f.dryRun || (!f.clear && !setting):
		return out, nil
	case f.clear:
		if out.Schedule != nil {
			if err := c.DeleteSleepSchedule(ctx, out.Schedule.ID); err != nil {
				return out, err
			}
			out.Schedule = nil
		}
		return out, nil
	case len(out.Apps)+len(out.Databases) == 0:
		return out, newValidationError("environment %q has no apps or databases", ref)
	}
	var saved apiclient.SleepSchedule
	if out.Schedule == nil {
		saved, err = c.CreateSleepSchedule(ctx, apiclient.SleepSchedule{Name: envHoursScheduleName(id), Timezone: f.timezone,
			SleepCron: f.sleep, WakeCron: f.wake, Apps: out.Apps, Databases: out.Databases, Enabled: true})
	} else {
		patch := apiclient.SleepSchedulePatch{Apps: &out.Apps, Databases: &out.Databases}
		if f.sleep != "" {
			patch.SleepCron = &f.sleep
		}
		if f.wake != "" {
			patch.WakeCron = &f.wake
		}
		if f.timezone != "" {
			patch.Timezone = &f.timezone
		}
		saved, err = c.UpdateSleepSchedule(ctx, out.Schedule.ID, patch)
	}
	if err != nil {
		return out, err
	}
	out.Schedule = &saved
	return out, nil
}

func printEnvHours(w io.Writer, r envHoursResult) {
	_, _ = fmt.Fprintf(w, "apps: %s\ndatabases: %s\n", namesOrNone(r.Apps), namesOrNone(r.Databases))
	switch {
	case r.DryRun:
		_, _ = fmt.Fprintln(w, "dry run, nothing changed")
	case r.Schedule == nil:
		_, _ = fmt.Fprintln(w, "no off hours schedule")
	default:
		s := r.Schedule
		_, _ = fmt.Fprintf(w, "sleep %q, wake %q (%s), enabled %t\n", s.SleepCron, s.WakeCron, s.Timezone, s.Enabled)
	}
}

func namesOrNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}
