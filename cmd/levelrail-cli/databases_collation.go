package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesCollation dispatches "databases collation check|fix|stop <database>".
func runDatabasesCollation(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 7335a4646dc1
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, databasesCollationUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, databasesCollationUsage(prog))
		return exitOK
	case "check":
		return runDatabasesCollationCheck(prog, args[1:], stdout, stderr, lookupEnv)
	case "fix":
		return runDatabasesCollationFix(prog, args[1:], stdin, stdout, stderr, lookupEnv)
	case "stop":
		return runDatabasesCollationStop(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown databases collation subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, databasesCollationUsage(prog))
		return exitUsage
	}
}

func databasesCollationUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases collation check <database>                    say whether the text indexes still match the image's system library
  %[1]s databases collation fix <database> [--dry-run] [flags]  show the plan, ask, then rebuild the indexes while the database stays online
  %[1]s databases collation stop <database>                     stop a running rebuild, finished indexes stay

A newer image can sort text differently. Indexes built before that can miss rows or accept duplicates until they are rebuilt.
Do not deploy schema changes to the database during a rebuild.
`, prog)
}

func runDatabasesCollationCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseDBAccess(prog, "databases collation check", "databases collation check <database> [flags]", args, 1, "a database", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	res, err := c.client.CheckDatabaseCollation(context.Background(), c.rest[0])
	if err != nil {
		return c.fail(fmt.Errorf("databases collation check: %w", err))
	}
	return c.result(res, func() { printCollationCheck(stdout, res) })
}

func runDatabasesCollationFix(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var confirm string
	var dryRun, blocking, leftovers bool
	var waitP *bool
	var timeoutP *string
	c, code, ok := parseDBAccess(prog, "databases collation fix", "databases collation fix <database> [flags]", args, 1, "a database", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&dryRun, "dry-run", false, "only show the plan")
		fs.StringVar(&confirm, "confirm", "", "must equal the database name to skip the interactive prompt")
		fs.BoolVar(&blocking, "allow-blocking", false, "also rebuild exclusion constraints, reads and writes of their tables wait meanwhile")
		fs.BoolVar(&leftovers, "remove-leftovers", false, "also remove unfinished index copies the plan lists")
		waitP, timeoutP = opWaitFlags(fs, "rebuild")
	})
	if !ok {
		return code
	}
	limit, err := opWaitLimit(waitP, timeoutP)
	if err != nil {
		return c.fail(err)
	}
	ctx, name := context.Background(), c.rest[0]
	plan, err := c.client.CheckDatabaseCollation(ctx, name)
	if err != nil {
		return c.fail(fmt.Errorf("databases collation fix: %w", err))
	}
	if dryRun || plan.RefusedCode == "nothing_to_do" {
		return c.result(plan, func() { printCollationCheck(stdout, plan) })
	}
	printCollationCheck(stderr, plan)
	if !plan.CanRebuild {
		return c.fail(errors.New(plan.Refused))
	}
	if err := confirmDatabaseName(name, confirm, fmt.Sprintf("This rebuilds %d indexes of database %s. Backups and upgrades of it wait meanwhile. Do not deploy schema changes to it until the rebuild ends.", plan.Indexes, name), stdin, stderr); err != nil {
		return c.fail(err)
	}
	run, err := c.client.RebuildDatabaseCollation(ctx, name, apiclient.CollationRebuildRequest{
		PlanHash: plan.PlanHash, Confirm: name, AllowBlocking: blocking, RemoveLeftovers: leftovers,
	})
	if err != nil {
		return c.fail(fmt.Errorf("databases collation fix: %w", err))
	}
	if limit == 0 {
		return c.result(run, func() {
			_, _ = fmt.Fprintf(stdout, "rebuild %s started; check \"%s databases collation check %s\" for progress\n", run.ID, prog, name)
		})
	}
	run, code, err = waitForOperation(ctx, limit, opWaitPollInterval, run,
		func(v apiclient.CollationRun) string {
			if v.Status == "incomplete" {
				return "failed"
			}
			return v.Status
		},
		func(ctx context.Context) (apiclient.CollationRun, bool, error) {
			now, err := c.client.GetDatabaseCollationRun(ctx, name)
			if err != nil {
				return run, false, err
			}
			// The run exists before the start is answered, so a missing one means the server restarted.
			if now == nil || now.ID != run.ID {
				return run, false, errors.New("the server restarted during this rebuild; run the check again to see what is left")
			}
			return *now, true, nil
		})
	if err != nil {
		return c.fail(fmt.Errorf("wait for rebuild %s: %w", run.ID, err))
	}
	if printed := c.result(run, func() { printCollationRun(stdout, run) }); printed != exitOK {
		return printed
	}
	return code
}

func runDatabasesCollationStop(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseDBAccess(prog, "databases collation stop", "databases collation stop <database> [flags]", args, 1, "a database", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	ctx, name := context.Background(), c.rest[0]
	run, err := c.client.GetDatabaseCollationRun(ctx, name)
	if err != nil {
		return c.fail(fmt.Errorf("databases collation stop: %w", err))
	}
	if run == nil || run.Status != "running" {
		return c.fail(newValidationError("no rebuild is running on database %q", name))
	}
	stopped, err := c.client.StopDatabaseCollation(ctx, name, run.ID)
	if err != nil {
		return c.fail(fmt.Errorf("databases collation stop: %w", err))
	}
	return c.result(stopped, func() {
		_, _ = fmt.Fprintf(stdout, "stopping, %s. Run \"%s databases collation fix %s\" to go on\n", stopped.Summary, prog, name)
	})
}

func printCollationCheck(w io.Writer, p apiclient.CollationCheck) {
	_, _ = fmt.Fprintln(w, p.Summary)
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "DATABASE\tSTATE\tBUILT WITH\tIMAGE HAS\tINDEXES")
	for _, d := range p.Databases {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\n", d.Name, d.State, orUnknown(d.Recorded), orUnknown(d.Actual), d.Indexes)
	}
	_ = tw.Flush()
	for _, i := range p.Rebuild {
		_, _ = fmt.Fprintf(w, "rebuild %s: %s.%s on %s, %s", i.Database, i.Schema, i.Index, i.Table, humanBytes(i.Bytes))
		if i.Blocking {
			_, _ = fmt.Fprint(w, ", only with --allow-blocking")
		}
		_, _ = fmt.Fprintln(w)
	}
	for _, i := range p.Unusable {
		_, _ = fmt.Fprintf(w, "not used by Postgres, %s: %s.%s on %s", i.Database, i.Schema, i.Index, i.Table)
		if i.Leftover {
			_, _ = fmt.Fprint(w, ", an unfinished copy, --remove-leftovers drops it")
		}
		_, _ = fmt.Fprintln(w)
	}
	if p.Truncated {
		_, _ = fmt.Fprintln(w, "the list is shortened, the totals count every index")
	}
	if p.NeedBytes > 0 {
		_, _ = fmt.Fprintf(w, "needs %s of free disk space, %s is free\n", humanBytes(p.NeedBytes), humanBytes(p.FreeBytes))
	}
	if p.ReadCopies > 0 {
		_, _ = fmt.Fprintf(w, "%d read copies get the rebuilt indexes from this server and must run the same image\n", p.ReadCopies)
	}
	if p.Refused != "" && p.RefusedCode != "nothing_to_do" {
		_, _ = fmt.Fprintln(w, "cannot rebuild now: "+p.Refused)
	}
	if p.Run != nil {
		printCollationRun(w, *p.Run)
	}
}

func orUnknown(v string) string {
	if v == "" {
		return "unknown"
	}
	return v
}

func printCollationRun(w io.Writer, r apiclient.CollationRun) {
	_, _ = fmt.Fprintf(w, "rebuild %s: %s, %s\n", r.ID, r.Status, r.Summary)
	if r.Current != "" {
		_, _ = fmt.Fprintf(w, "working on %s in %s\n", r.Current, r.Database)
	}
	if r.Error != "" {
		_, _ = fmt.Fprintln(w, r.Error)
	}
	for _, p := range r.Problems {
		_, _ = fmt.Fprintf(w, "- %s: %s\n", p.Database, p.Message)
	}
}
