package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func databasesBranchRefreshUsage(prog string) string {
	// ref: 193a71896275
	return fmt.Sprintf(`Usage:
  %[1]s databases branch refresh show <database> <branch> [flags]
  %[1]s databases branch refresh set <database> <branch> --cron "0 3 * * 1" [--timezone Z] --confirm <branch> [flags]
  %[1]s databases branch refresh run <database> <branch> --confirm <branch> [flags]
  %[1]s databases branch refresh pause|remove <database> <branch> [flags]

A refresh replaces the data of a Postgres branch with a new copy of its parent, masked with the
newest rules when the branch is anonymized. The branch keeps its name, address and credentials, and
keeps its old data when a refresh fails. A protected or production branch is never refreshed.
The schedule of an anonymized branch pauses when the parent gets a new column without a masking
rule. Add rules for the sensitive ones, then set the schedule again.
`, prog)
}

func runDatabasesBranchRefresh(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, databasesBranchRefreshUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, databasesBranchRefreshUsage(prog))
		return exitOK
	case "show":
		return runBranchRefreshShow(prog, rest, stdout, stderr, lookupEnv)
	case "set":
		return runBranchRefreshSet(prog, rest, stdout, stderr, lookupEnv)
	case "run":
		return runBranchRefreshRun(prog, rest, stdout, stderr, lookupEnv)
	case "pause":
		return runBranchRefreshPause(prog, rest, stdout, stderr, lookupEnv)
	case "remove":
		return runBranchRefreshRemove(prog, rest, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown databases branch refresh subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, databasesBranchRefreshUsage(prog))
		return exitUsage
	}
}

func parseBranchRefresh(prog, verb, extra string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), setup func(*flag.FlagSet)) (dbAccessCall, int, bool) {
	label := "databases branch refresh " + verb
	return parseDBAccess(prog, label, label+" <database> <branch> "+extra+"[flags]", args, 2, "a database name and a branch name", stdout, stderr, lookupEnv, setup)
}

func runBranchRefreshShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseBranchRefresh(prog, "show", "", args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	res, err := c.client.GetBranchRefresh(context.Background(), c.rest[0], c.rest[1])
	if err != nil {
		return c.fail(fmt.Errorf("show refresh of branch %q: %w", c.rest[1], err))
	}
	return c.result(res, func() { printBranchRefresh(stdout, res) })
}

func printBranchRefresh(w io.Writer, res apiclient.BranchRefresh) {
	if !res.Available {
		_, _ = fmt.Fprintf(w, "cannot be refreshed now: %s\n", oneLine(res.Reason, 200))
	}
	data := "unmasked copy, the source database has no masking rules"
	if res.Masked {
		data = "masked with the newest rules on every refresh"
	}
	_, _ = fmt.Fprintf(w, "data: %s\n%s\n", data, branchRefreshScheduleLine(res.Schedule))
	if len(res.Runs) == 0 {
		_, _ = fmt.Fprintln(w, "no refreshes yet")
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STARTED\tBY\tSTATUS\tTOOK\tREASON")
	for _, r := range res.Runs {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", sqlScheduleTime(&r.StartedAt), safeTerminalText(r.StartedBy), safeTerminalText(r.Status), time.Duration(r.DurationMs)*time.Millisecond, oneLine(r.Reason, 200))
	}
	_ = tw.Flush()
}

func branchRefreshScheduleLine(s *apiclient.BranchRefreshSchedule) string {
	if s == nil {
		return "schedule: none"
	}
	line := "schedule: " + safeTerminalText(s.Cron) + " (" + safeTerminalText(s.Timezone) + "), "
	if !s.Enabled {
		line += "paused: " + oneLine(s.PausedReason, 160)
		for _, name := range s.NewColumns {
			line += "\n  new column: " + safeTerminalText(name)
		}
		return line
	}
	return line + "next run " + sqlScheduleTime(s.NextRunAt)
}

// errBranchRefreshConfirm stops before any call, since a refresh replaces whatever was changed in the branch.
func errBranchRefreshConfirm(branch string) error {
	return fmt.Errorf("a refresh replaces all data in %q and ends its connections; add --confirm %s", branch, branch)
}

func runBranchRefreshSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var req apiclient.SetBranchRefreshRequest
	var set *flag.FlagSet
	c, code, ok := parseBranchRefresh(prog, "set", "--cron \"0 3 * * 1\" [--timezone Z] --confirm <branch> ", args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		set = fs
		fs.StringVar(&req.Cron, "cron", "", "five field cron expression, such as \"0 3 * * 1\""+scheduleWordsHelp)
		fs.StringVar(&req.Timezone, "timezone", "UTC", "timezone of the cron expression, such as Europe/Berlin")
		fs.StringVar(&req.Confirm, "confirm", "", "the branch name again")
	})
	if !ok {
		return code
	}
	if req.Cron == "" {
		return c.fail(errors.New("--cron is required"))
	}
	words, werr := scheduleFromWords("cron", &req.Cron)
	if werr != nil {
		return c.fail(werr)
	}
	if req.Confirm != c.rest[1] {
		return c.fail(errBranchRefreshConfirm(c.rest[1]))
	}
	// --timezone defaults to UTC, so keep the stored one unless it is passed.
	if !flagWasSet(set, "timezone") {
		cur, gerr := c.client.GetBranchRefresh(context.Background(), c.rest[0], c.rest[1])
		if gerr != nil && !isAPINotFound(gerr) {
			return c.fail(fmt.Errorf("read refresh of branch %q: %w", c.rest[1], gerr))
		}
		if cur.Schedule != nil && cur.Schedule.Timezone != "" {
			req.Timezone = cur.Schedule.Timezone
		}
	}
	res, err := c.client.SetBranchRefresh(context.Background(), c.rest[0], c.rest[1], req)
	if err != nil {
		return c.fail(fmt.Errorf("schedule refresh of branch %q: %w", c.rest[1], err))
	}
	words.print(stderr, req.Timezone)
	return c.result(res, func() { _, _ = fmt.Fprintln(stdout, branchRefreshScheduleLine(res.Schedule)) })
}

func runBranchRefreshRun(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var confirm string
	c, code, ok := parseBranchRefresh(prog, "run", "--confirm <branch> ", args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&confirm, "confirm", "", "the branch name again")
	})
	if !ok {
		return code
	}
	if confirm != c.rest[1] {
		return c.fail(errBranchRefreshConfirm(c.rest[1]))
	}
	res, err := c.client.RunBranchRefresh(context.Background(), c.rest[0], c.rest[1], confirm)
	if err != nil {
		return c.fail(fmt.Errorf("refresh branch %q: %w", c.rest[1], err))
	}
	return c.result(res, func() {
		_, _ = fmt.Fprintf(stdout, "refresh %s started; follow it with: %s databases branch refresh show %s %s\n", safeTerminalText(res.ID), prog, c.rest[0], c.rest[1])
	})
}

func runBranchRefreshPause(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseBranchRefresh(prog, "pause", "", args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	res, err := c.client.PauseBranchRefresh(context.Background(), c.rest[0], c.rest[1])
	if err != nil {
		return c.fail(fmt.Errorf("pause refresh of branch %q: %w", c.rest[1], err))
	}
	return c.result(res, func() { _, _ = fmt.Fprintln(stdout, branchRefreshScheduleLine(res.Schedule)) })
}

func runBranchRefreshRemove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseBranchRefresh(prog, "remove", "", args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if err := c.client.DeleteBranchRefresh(context.Background(), c.rest[0], c.rest[1]); err != nil {
		return c.fail(fmt.Errorf("remove refresh schedule of branch %q: %w", c.rest[1], err))
	}
	return c.result(map[string]any{"removed": true}, func() { _, _ = fmt.Fprintln(stdout, "refresh schedule removed, the branch keeps its data") })
}
