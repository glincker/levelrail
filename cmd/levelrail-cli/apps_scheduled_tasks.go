package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"
)

// runAppsScheduledTasks dispatches "apps scheduled-tasks <verb> [flags]"
// to one of create/list/get/update/delete/run, the CLI counterpart of
// internal/api/scheduled_tasks.go's own routes.
func runAppsScheduledTasks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsScheduledTasksUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsScheduledTasksUsage(prog))
		return exitOK
	case "create":
		return runAppsScheduledTasksCreate(prog, args[1:], stdout, stderr, lookupEnv)
	case "list":
		return runAppsScheduledTasksList(prog, args[1:], stdout, stderr, lookupEnv)
	case "get":
		return runAppsScheduledTasksGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "update":
		return runAppsScheduledTasksUpdate(prog, args[1:], stdout, stderr, lookupEnv)
	case "delete":
		return runAppsScheduledTasksDelete(prog, args[1:], stdout, stderr, lookupEnv)
	case "run":
		return runAppsScheduledTasksRun(prog, args[1:], stdout, stderr, lookupEnv)
	case "runs":
		return runAppsScheduledTasksRuns(prog, args[1:], stdout, stderr, lookupEnv)
	case "run-failed":
		return runAppsScheduledTasksRunFailed(prog, args[1:], stdout, stderr, lookupEnv)
	case "rerun":
		return runAppsScheduledTasksRerun(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps scheduled-tasks subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsScheduledTasksUsage(prog))
		return exitUsage
	}
}

func appsScheduledTasksUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps scheduled-tasks create <app> --schedule CRON [--disabled] -- <command> [args...]
  %[1]s apps scheduled-tasks list <app> [flags]
  %[1]s apps scheduled-tasks get <app> <id> [flags]
  %[1]s apps scheduled-tasks update <app> <id> [--schedule CRON] [--disabled] [-- <command> [args...]]
  %[1]s apps scheduled-tasks delete <app> <id> [flags]
  %[1]s apps scheduled-tasks run <app> <id> [flags]
  %[1]s apps scheduled-tasks run-failed [--app NAME] [--since 24h] [--dry-run] [--yes] [--wait]
  %[1]s apps scheduled-tasks runs <app> <id> [--status S] [--grep TEXT] [--since 7d] [--until T]
  %[1]s apps scheduled-tasks rerun <app> <id> <run> [--env KEY=VALUE] [-- <command> [args...]]

Manage an app's scheduled tasks: an arbitrary command run inside its
currently running container on a cron schedule. <command> is a real argv
run directly, no shell involved, the same contract "%[1]s apps exec"
documents; the "--" before it is required whenever the command itself
takes flags. AbilityWrite-gated server-side on every verb but list/get
(AbilityRead), AbilityDeploy on run.

Run "%[1]s apps scheduled-tasks <subcommand> -h" for a subcommand's own
flags.
`, prog)
}

func scheduledTaskFlags(fs *flag.FlagSet, schedule *string, disabled *bool, concurrencyPolicy *string) {
	fs.StringVar(schedule, "schedule", "", "standard 5-field cron expression, e.g. \"*/5 * * * *\" (required)"+scheduleWordsHelp)
	fs.BoolVar(disabled, "disabled", false, "create/save the task disabled (default: enabled)")
	fs.StringVar(concurrencyPolicy, "concurrency-policy", "", "what happens if a previous run is still in flight when this task's next run is due: allow, forbid, or replace, or queue (default: allow)")
}

// ok is false once help, a parse error, or a missing command has been reported.
func parseScheduledTaskArgs(fs *flag.FlagSet, args []string, stderr io.Writer, prog, cmdLabel string, nArgs int) (leading, command []string, exitCode int, ok bool) {
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, nil, exitOK, false
		}
		return nil, nil, exitUsage, false
	}

	rest := fs.Args()
	if len(rest) < nArgs+1 {
		label := "an app name, a cron schedule, and a command"
		if nArgs == 2 {
			label = "an app name, a task id, a cron schedule, and a command"
		}
		_, _ = fmt.Fprintf(stderr, "%s: %s requires %s (use -- before the command)\n\n", prog, cmdLabel, label)
		fs.Usage()
		return nil, nil, exitUsage, false
	}
	return rest[:nArgs], rest[nArgs:], exitOK, true
}

func runAppsScheduledTasksCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps scheduled-tasks create", "print the created task as JSON to stdout and nothing else", stderr)
	var schedule string
	var disabled bool
	var concurrencyPolicy string
	scheduledTaskFlags(fs, &schedule, &disabled, &concurrencyPolicy)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsScheduledTasksCreateUsage(prog)) }

	leading, command, code, ok := parseScheduledTaskArgs(fs, args, stderr, prog, "apps scheduled-tasks create", 1)
	if !ok {
		return code
	}
	appName := leading[0]
	tokenFlag, apiURLFlag, profileFlag, jsonOut := *tokenFlagP, *apiURLFlagP, *profileFlagP, *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	if schedule == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--schedule is required"))
	}

	words, werr := scheduleFromWords("schedule", &schedule)
	if werr != nil {
		return reportError(stdout, stderr, jsonOut, werr)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	created, err := client.CreateScheduledTask(context.Background(), appName, scheduledTaskRequest{
		Command: command, Schedule: schedule, Enabled: !disabled, ConcurrencyPolicy: concurrencyPolicy,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create scheduled task for app %q: %w", appName, err))
	}

	words.print(stderr, created.Timezone)
	return writeResult(stdout, stderr, of, created, func() {
		_, _ = fmt.Fprintf(stdout, "scheduled task %q created for app %q\n", created.ID, appName)
	})
}

func appsScheduledTasksCreateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps scheduled-tasks create <app> --schedule CRON [--disabled] -- <command> [args...]

Creates a new scheduled task for <app>. <command> is executed directly
as argv inside the app's container, no shell involved.

Flags:
  --schedule string       standard 5-field cron expression (required)
  --disabled                 create the task disabled (default: enabled)
  --concurrency-policy string  allow, forbid, replace, or queue: what happens if a previous run is still in flight when this task's next run is due (default: allow)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the created task as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsScheduledTasksList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps scheduled-tasks list", "print tasks as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsScheduledTasksListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	appName, ok := requireOneArg(fs, stderr, prog, "apps scheduled-tasks list", "app name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	tasks, err := client.ListScheduledTasks(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list scheduled tasks for app %q: %w", appName, err))
	}

	return writeResult(stdout, stderr, of, tasks, func() { printScheduledTasksTable(stdout, appName, tasks) })
}

func printScheduledTasksTable(out io.Writer, app string, tasks []scheduledTaskResource) {
	if len(tasks) == 0 {
		_, _ = fmt.Fprintln(out, emptyNextStep("scheduled tasks", "apps scheduled-tasks create "+shellWord(app)+" --schedule CRON -- <command>"))
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tCOMMAND\tSCHEDULE\tENABLED\tCONCURRENCY\tLAST RUN\tCONSECUTIVE FAILURES")
	for _, t := range tasks {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%s\t%s\t%d\n", t.ID, flattenCell(strings.Join(t.Command, " ")), t.Schedule, t.Enabled, t.ConcurrencyPolicy, lastRunSummary(t), t.ConsecutiveFailures)
	}
	_ = tw.Flush()
}

func appsScheduledTasksListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps scheduled-tasks list <app> [flags]

Lists an app's scheduled tasks.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print tasks as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// appAndTaskIDLabel is requireArgs' argsLabel for every "apps
// scheduled-tasks <verb> <app> <id>" subcommand (get/delete/run).
const appAndTaskIDLabel = "an app name and a task id"

// parseAppAndTaskID runs fs.Parse then extracts the <app> <id> pair
// get/delete/run all take with no other positional arguments, the
// common shape those three subcommands share.
func parseAppAndTaskID(fs *flag.FlagSet, args []string, stderr io.Writer, prog, cmdLabel string) (appName, id string, exitCode int, ok bool) {
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return "", "", exitOK, false
		}
		return "", "", exitUsage, false
	}
	rest, argsOK := requireArgs(fs, stderr, prog, cmdLabel, appAndTaskIDLabel, 2)
	if !argsOK {
		return "", "", exitUsage, false
	}
	return rest[0], rest[1], exitOK, true
}

func runAppsScheduledTasksGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps scheduled-tasks get", "print the task as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsScheduledTasksGetUsage(prog)) }

	appName, id, code, ok := parseAppAndTaskID(fs, args, stderr, prog, "apps scheduled-tasks get")
	if !ok {
		return code
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut := *tokenFlagP, *apiURLFlagP, *profileFlagP, *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	task, err := client.GetScheduledTask(context.Background(), appName, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get scheduled task %q: %w", id, err))
	}

	return writeResult(stdout, stderr, of, task, func() { printScheduledTaskHuman(stdout, task) })
}

func printScheduledTaskHuman(out io.Writer, t scheduledTaskResource) {
	_, _ = fmt.Fprintf(out, "id:        %s\n", t.ID)
	_, _ = fmt.Fprintf(out, "app:       %s\n", t.ServiceName)
	_, _ = fmt.Fprintf(out, "command:   %s\n", strings.Join(t.Command, " "))
	_, _ = fmt.Fprintf(out, "schedule:  %s\n", t.Schedule)
	_, _ = fmt.Fprintf(out, "enabled:   %t\n", t.Enabled)
	_, _ = fmt.Fprintf(out, "concurrency policy: %s\n", t.ConcurrencyPolicy)
	_, _ = fmt.Fprintf(out, "last run:  %s\n", lastRunSummary(t))
	if t.ConsecutiveFailures > 0 {
		_, _ = fmt.Fprintf(out, "consecutive failures: %d\n", t.ConsecutiveFailures)
	}
	if t.LastRunOutput != "" {
		_, _ = fmt.Fprintf(out, "output:\n%s\n", t.LastRunOutput)
	}
}

func lastRunSummary(t scheduledTaskResource) string {
	if t.LastRunAt == nil {
		return "never"
	}
	return fmt.Sprintf("%s (%s)", t.LastRunAt.Format("2006-01-02T15:04:05Z07:00"), t.LastRunStatus)
}

func appsScheduledTasksGetUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps scheduled-tasks get <app> <id> [flags]

Shows one scheduled task, including its most recent run outcome and
output.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the task as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsScheduledTasksUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps scheduled-tasks update", "print the updated task as JSON to stdout and nothing else", stderr)
	var schedule string
	var disabled bool
	var concurrencyPolicy string
	scheduledTaskFlags(fs, &schedule, &disabled, &concurrencyPolicy)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsScheduledTasksUpdateUsage(prog)) }

	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	rest := fs.Args()
	if len(rest) < 2 {
		_, _ = fmt.Fprintf(stderr, "%s: apps scheduled-tasks update requires %s\n\n", prog, appAndTaskIDLabel)
		fs.Usage()
		return exitUsage
	}
	appName, id, command := rest[0], rest[1], rest[2:]
	tokenFlag, apiURLFlag, profileFlag, jsonOut := *tokenFlagP, *apiURLFlagP, *profileFlagP, *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	words, werr := scheduleFromWords("schedule", &schedule)
	if werr != nil {
		return reportError(stdout, stderr, jsonOut, werr)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	// The route replaces every field, so anything not passed is resent as saved.
	current, err := client.GetScheduledTask(context.Background(), appName, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get scheduled task %q: %w", id, err))
	}
	req := scheduledTaskRequest{Command: current.Command, Schedule: current.Schedule, Enabled: current.Enabled, ConcurrencyPolicy: current.ConcurrencyPolicy}
	if len(command) > 0 {
		req.Command = command
	}
	if flagWasSet(fs, "schedule") {
		req.Schedule = schedule
	}
	if flagWasSet(fs, "disabled") {
		req.Enabled = !disabled
	}
	if flagWasSet(fs, "concurrency-policy") {
		req.ConcurrencyPolicy = concurrencyPolicy
	}
	updated, err := client.UpdateScheduledTask(context.Background(), appName, id, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update scheduled task %q: %w", id, err))
	}

	words.print(stderr, updated.Timezone)
	return writeResult(stdout, stderr, of, updated, func() {
		_, _ = fmt.Fprintf(stdout, "scheduled task %q updated\n", updated.ID)
	})
}

func appsScheduledTasksUpdateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps scheduled-tasks update <app> <id> [--schedule CRON] [--disabled] [-- <command> [args...]]

Changes a scheduled task. Only what you pass changes: every flag or
command left out keeps its saved value.

Flags:
  --schedule string       standard 5-field cron expression
  --disabled                 save the task disabled (--disabled=false enables it)
  --concurrency-policy string  allow, forbid, replace, or queue: what happens if a previous run is still in flight when this task's next run is due
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the updated task as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsScheduledTasksDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps scheduled-tasks delete", "print {} to stdout on success instead of a plain confirmation", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsScheduledTasksDeleteUsage(prog)) }

	appName, id, code, ok := parseAppAndTaskID(fs, args, stderr, prog, "apps scheduled-tasks delete")
	if !ok {
		return code
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut := *tokenFlagP, *apiURLFlagP, *profileFlagP, *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.DeleteScheduledTask(context.Background(), appName, id); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete scheduled task %q: %w", id, err))
	}

	return writeResult(stdout, stderr, of, map[string]any{}, func() {
		_, _ = fmt.Fprintf(stdout, "scheduled task %q deleted\n", id)
	})
}

func appsScheduledTasksDeleteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps scheduled-tasks delete <app> <id> [flags]

Deletes a scheduled task.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print {} to stdout on success instead of a plain confirmation
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsScheduledTasksRun(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps scheduled-tasks run", "print the task as JSON to stdout and nothing else", stderr)
	wait := fs.Bool("wait", false, "block until the run settles, print its output; exit 5 when it failed")
	poll := fs.Duration("poll", 2*time.Second, "status poll interval with --wait")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsScheduledTasksRunUsage(prog)) }

	appName, id, code, ok := parseAppAndTaskID(fs, args, stderr, prog, "apps scheduled-tasks run")
	if !ok {
		return code
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut := *tokenFlagP, *apiURLFlagP, *profileFlagP, *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	started, err := client.RunScheduledTask(context.Background(), appName, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("run scheduled task %q: %w", id, err))
	}
	if *wait {
		return waitForJobRun(prog, client, appName, id, started.RunID, *poll, of, stdout, stderr, jsonOut)
	}

	return writeResult(stdout, stderr, of, started, func() {
		_, _ = fmt.Fprintf(stdout, "run started for scheduled task %q (use \"%s apps scheduled-tasks get %s %s\" to see the result)\n", id, prog, appName, id)
	})
}

func appsScheduledTasksRunUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps scheduled-tasks run <app> <id> [flags]

Triggers an immediate run of a scheduled task, the same command the cron
schedule itself would run. Returns as soon as the attempt is recorded and
under way, not once the command finishes, unless --wait is set.

Flags:
  --wait                   wait for the run, print its output, exit 5 when it failed
  --poll duration         status poll interval with --wait (default 2s)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the task as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func writeScheduledTaskResult(stdout, stderr io.Writer, of outputFlags, value any, plainOut func()) int {
	return writeResult(stdout, stderr, of, value, plainOut)
}
