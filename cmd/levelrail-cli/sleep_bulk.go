package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSleep implements "sleep now", "sleep wake" and "sleep schedule".
func runSleep(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 44235d6413d2
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stderr, sleepUsage(prog))
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	switch args[0] {
	case "now":
		return runSleepBulk(prog, "sleep", "sleep now", args[1:], stdout, stderr, lookupEnv)
	case "wake":
		return runSleepBulk(prog, "wake", "sleep wake", args[1:], stdout, stderr, lookupEnv)
	case "schedule":
		return runSleepSchedule(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown sleep command %q\n\n%s", prog, args[0], sleepUsage(prog))
	return exitUsage
}

func splitNames(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
}

func runSleepBulk(prog, action, command string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, command, "print the plan as JSON to stdout and nothing else", stderr)
	apps := fs.String("apps", "", "comma separated app names")
	databases := fs.String("databases", "", "comma separated database names")
	planOnly := fs.Bool("plan", false, "show what would happen without changing anything")
	planHash := fs.String("plan-hash", "", "refuse if the plan changed since this dry run")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, sleepUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	// The global --dry-run flag means the same as --plan here: the plan is a real read.
	plan := *planOnly || dryRunRequested
	dryRunRequested = false
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	call := client.ApplySleepBulk
	if plan {
		call = client.PlanSleepBulk
	}
	res, err := call(context.Background(), apiclient.SleepBulkRequest{Action: action, Apps: splitNames(*apps), Databases: splitNames(*databases), ExpectedPlanHash: *planHash})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", command, err))
	}
	code := writeResult(stdout, stderr, of, res, func() { printSleepPlan(stdout, res) })
	for _, it := range res.Items {
		if res.Applied && it.Status != "done" && it.Status != "skipped" && code == exitOK {
			code = exitCheckFailed
		}
	}
	return code
}

func printSleepPlan(w io.Writer, p apiclient.SleepBulkPlan) {
	if !p.Applied {
		_, _ = fmt.Fprintf(w, "plan to %s (hash %s), nothing changed\n", p.Action, p.PlanHash)
	}
	for _, it := range p.Items {
		_, _ = fmt.Fprintf(w, "%d. %s %s: %s\n", it.Wave, it.Kind, it.Name, it.Status)
		for _, r := range it.Reasons {
			_, _ = fmt.Fprintf(w, "     %s: %s\n", r.Code, r.Detail)
		}
		if len(it.Dependents) > 0 || it.HiddenDependents > 0 {
			_, _ = fmt.Fprintf(w, "     used by: %s", strings.Join(it.Dependents, ", "))
			if it.HiddenDependents > 0 {
				_, _ = fmt.Fprintf(w, " (+%d you cannot view)", it.HiddenDependents)
			}
			_, _ = fmt.Fprintln(w)
		}
	}
}

func runSleepSchedule(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, sleepUsage(prog))
		return exitUsage
	}
	verb, command := args[0], "sleep schedule "+args[0]
	if !slices.Contains([]string{"list", "create", "delete", "edit", "pause", "resume", "run"}, verb) {
		_, _ = fmt.Fprint(stderr, sleepUsage(prog))
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, command, "print the result as JSON to stdout and nothing else", stderr)
	s := apiclient.SleepSchedule{Enabled: true}
	var apps, databases string
	if verb == "create" {
		fs.StringVar(&s.Name, "name", "", "schedule name")
		fs.StringVar(&s.Timezone, "timezone", "UTC", "IANA timezone the cron times are read in")
		fs.StringVar(&s.SleepCron, "sleep-cron", "", "when to sleep, five field cron"+scheduleWordsHelp)
		fs.StringVar(&s.WakeCron, "wake-cron", "", "when to wake, five field cron"+scheduleWordsHelp)
		fs.StringVar(&apps, "apps", "", "comma separated app names")
		fs.StringVar(&databases, "databases", "", "comma separated database names")
	}
	var patch apiclient.SleepSchedulePatch
	var runAction string
	if verb == "edit" {
		patch.Name, patch.Timezone, patch.SleepCron, patch.WakeCron = new(string), new(string), new(string), new(string)
		fs.StringVar(patch.Name, "name", "", "new schedule name")
		fs.StringVar(patch.Timezone, "timezone", "", "new IANA timezone")
		fs.StringVar(patch.SleepCron, "sleep", "", "new sleep cron, empty string clears it"+scheduleWordsHelp)
		fs.StringVar(patch.WakeCron, "wake", "", "new wake cron, empty string clears it"+scheduleWordsHelp)
		fs.StringVar(&apps, "apps", "", "replace the app list, comma separated")
		fs.StringVar(&databases, "databases", "", "replace the database list, comma separated")
	}
	if verb == "run" {
		fs.StringVar(&runAction, "action", "", "sleep or wake")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, sleepUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", command, err)) }
	switch verb {
	case "list":
		list, err := client.ListSleepSchedules(ctx)
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, list, func() {
			for _, x := range list {
				printSleepSchedule(stdout, x)
			}
		})
	case "create":
		sleepWords, werr := scheduleFromWords("sleep-cron", &s.SleepCron)
		if werr != nil {
			return fail(werr)
		}
		wakeWords, werr2 := scheduleFromWords("wake-cron", &s.WakeCron)
		if werr2 != nil {
			return fail(werr2)
		}
		s.Apps, s.Databases = splitNames(apps), splitNames(databases)
		out, err := client.CreateSleepSchedule(ctx, s)
		if err != nil {
			return fail(err)
		}
		sleepWords.print(stderr, out.Timezone)
		wakeWords.print(stderr, out.Timezone)
		return writeResult(stdout, stderr, of, out, func() { printSleepSchedule(stdout, out) })
	}
	id, ok := requireOneArg(fs, stderr, prog, command, "schedule id")
	if !ok {
		return exitUsage
	}
	switch verb {
	case "edit":
		return runSleepScheduleEdit(fs, patch, apps, databases, id, client, fail, stdout, stderr, of)
	case "pause", "resume":
		call := client.PauseSleepSchedule
		if verb == "resume" {
			call = client.ResumeSleepSchedule
		}
		out, err := call(ctx, id)
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, out, func() { printSleepSchedule(stdout, out) })
	case "run":
		if runAction != "sleep" && runAction != "wake" {
			_, _ = fmt.Fprintf(stderr, "%s: --action must be sleep or wake\n", prog)
			return exitValidation
		}
		out, err := client.RunSleepSchedule(ctx, id, runAction)
		if err != nil {
			return fail(err)
		}
		code := writeResult(stdout, stderr, of, out, func() { printSleepSchedule(stdout, out.Schedule); printSleepPlan(stdout, out.Plan) })
		for _, it := range out.Plan.Items {
			if it.Status != "done" && it.Status != "skipped" && code == exitOK {
				code = exitCheckFailed
			}
		}
		return code
	}
	if err := client.DeleteSleepSchedule(ctx, id); err != nil {
		return fail(err)
	}
	return writeResult(stdout, stderr, of, map[string]string{"deleted": id}, func() { _, _ = fmt.Fprintf(stdout, "deleted %s\n", id) })
}

// runSleepScheduleEdit sends only the flags the user set, so an unset flag never overwrites a stored value.
func runSleepScheduleEdit(fs *flag.FlagSet, patch apiclient.SleepSchedulePatch, apps, databases, id string, client *apiclient.Client, fail func(error) int, stdout, stderr io.Writer, of outputFlags) int {
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if !set["name"] {
		patch.Name = nil
	}
	if !set["timezone"] {
		patch.Timezone = nil
	}
	if !set["sleep"] {
		patch.SleepCron = nil
	}
	if !set["wake"] {
		patch.WakeCron = nil
	}
	if set["apps"] {
		list := splitNames(apps)
		patch.Apps = &list
	}
	if set["databases"] {
		list := splitNames(databases)
		patch.Databases = &list
	}
	if len(set) == 0 {
		_, _ = fmt.Fprintln(stderr, "sleep schedule edit: set at least one of --name, --timezone, --sleep, --wake, --apps, --databases")
		return exitValidation
	}
	var sleepWords, wakeWords scheduleNote
	var werr error
	if patch.SleepCron != nil {
		if sleepWords, werr = scheduleFromWords("sleep", patch.SleepCron); werr != nil {
			return fail(werr)
		}
	}
	if patch.WakeCron != nil {
		if wakeWords, werr = scheduleFromWords("wake", patch.WakeCron); werr != nil {
			return fail(werr)
		}
	}
	out, err := client.UpdateSleepSchedule(context.Background(), id, patch)
	if err != nil {
		return fail(err)
	}
	sleepWords.print(stderr, out.Timezone)
	wakeWords.print(stderr, out.Timezone)
	return writeResult(stdout, stderr, of, out, func() { printSleepSchedule(stdout, out) })
}

func printSleepSchedule(w io.Writer, s apiclient.SleepSchedule) {
	_, _ = fmt.Fprintf(w, "%s %s (%s) sleep=%q wake=%q apps=%s databases=%s\n", s.ID, s.Name, s.Timezone, s.SleepCron, s.WakeCron, strings.Join(s.Apps, ","), strings.Join(s.Databases, ","))
	if !s.Enabled {
		_, _ = fmt.Fprintln(w, "  paused")
	} else {
		_, _ = fmt.Fprintf(w, "  next sleep %s, next wake %s\n", orDash(s.NextSleep), orDash(s.NextWake))
	}
	if s.LastResult != "" {
		_, _ = fmt.Fprintf(w, "  last run %s: %s\n", s.LastRunAt, s.LastResult)
	}
}

func sleepUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s sleep now --apps a,b --databases c [--plan]    put apps to sleep, then databases
  %[1]s sleep wake --apps a,b --databases c [--plan]   wake databases, wait until ready, then apps
  %[1]s sleep schedule list                            list sleep schedules
  %[1]s sleep schedule create --name nights --timezone Europe/Berlin --sleep-cron "0 20 * * 1-5" --wake-cron "0 7 * * 1-5" --apps a,b
  %[1]s sleep schedule edit <id> [--name n --timezone tz --sleep "cron" --wake "cron" --apps a,b --databases c]
  %[1]s sleep schedule pause <id>                      stop a schedule without deleting it
  %[1]s sleep schedule resume <id>                     start it again, missed runs are not replayed
  %[1]s sleep schedule run <id> --action sleep|wake    run it now with your own permissions
  %[1]s sleep schedule delete <id>

Run --plan first to see the order, blockers and dependents. A schedule runs with
the current permissions of whoever created or last edited it. Wake never starts anything that
was stopped by hand.

Flags:
  --plan                    show what would happen without changing anything
  --plan-hash string        refuse if the plan changed since this dry run
  --token string            API token (default: %[2]s env var, then the credentials file)
  --api-url string          control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string          named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print JSON to stdout, nothing else
  -h, --help                show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
