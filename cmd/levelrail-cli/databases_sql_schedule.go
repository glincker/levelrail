package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func databasesSQLSchedulesUsage(prog string) string {
	// ref: 926b29f20b5a
	return fmt.Sprintf(`Usage:
  %[1]s databases sql-schedules list (<database> | --all) [flags]
  %[1]s databases sql-schedules add <database> --name N --cron "0 3 * * *" (--sql "..." | --sql-file F) [--timezone Z] [--write --confirm <database>] [flags]
  %[1]s databases sql-schedules edit <database> <id> [--name N] [--cron "0 3 * * *"] [--timezone Z] [flags]
  %[1]s databases sql-schedules run <database> <id> [--confirm <database>] [--wait] [flags]
  %[1]s databases sql-schedules runs <database> <id> [--limit N] [--rows] [flags]
  %[1]s databases sql-schedules pause|resume <database> <id> [flags]
  %[1]s databases sql-schedules delete <database> <id> --yes [flags]
`, prog)
}

func runDatabasesSQLSchedules(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, databasesSQLSchedulesUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, databasesSQLSchedulesUsage(prog))
		return exitOK
	case "list":
		return runSQLSchedulesList(prog, rest, stdout, stderr, lookupEnv)
	case "add":
		return runSQLSchedulesAdd(prog, rest, stdout, stderr, lookupEnv)
	case "edit":
		return runSQLSchedulesEdit(prog, rest, stdout, stderr, lookupEnv)
	case "run":
		return runSQLSchedulesRun(prog, rest, stdout, stderr, lookupEnv)
	case "runs":
		return runSQLSchedulesRuns(prog, rest, stdout, stderr, lookupEnv)
	case "pause":
		return runSQLSchedulesSwitch(prog, "pause", rest, stdout, stderr, lookupEnv)
	case "resume":
		return runSQLSchedulesSwitch(prog, "resume", rest, stdout, stderr, lookupEnv)
	case "delete":
		return runSQLSchedulesDelete(prog, rest, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown databases sql-schedules subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, databasesSQLSchedulesUsage(prog))
		return exitUsage
	}
}

func runSQLSchedulesList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var all bool
	wantArgs, argLabel := 1, "a database name"
	if slices.Contains(args, "--all") || slices.Contains(args, "-all") {
		wantArgs, argLabel = 0, "no database name with --all"
	}
	c, code, ok := parseDBAccess(prog, "databases sql-schedules list", "databases sql-schedules list (<database> | --all) [flags]", args, wantArgs, argLabel, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&all, "all", false, "list the scheduled SQL of every database you can read")
	})
	if !ok {
		return code
	}
	if wantArgs == 0 {
		return listAllSQLSchedules(c)
	}
	rows, err := c.client.ListSQLSchedules(context.Background(), c.rest[0])
	if err != nil {
		return c.fail(fmt.Errorf("list scheduled SQL of database %q: %w", c.rest[0], err))
	}
	return c.result(rows, func() {
		if len(rows) == 0 {
			_, _ = fmt.Fprintln(stdout, "no scheduled SQL")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, sqlScheduleHeader)
		for _, s := range rows {
			_, _ = fmt.Fprintln(tw, sqlScheduleLine(s))
		}
		_ = tw.Flush()
	})
}

const sqlScheduleHeader = "ID\tNAME\tCRON\tTIMEZONE\tCHANGES DATA\tNEXT\tLAST"

func sqlScheduleLine(s apiclient.SQLSchedule) string {
	next, last := "paused: "+oneLine(s.PausedReason, 80), "-"
	if s.Enabled {
		next = sqlScheduleTime(s.NextRunAt)
	}
	if s.LastRun != nil {
		last = safeTerminalText(s.LastRun.Status) + " " + sqlScheduleTime(&s.LastRun.DueAt)
	}
	return fmt.Sprintf("%s\t%s\t%s\t%s\t%t\t%s\t%s", safeTerminalText(s.ID), oneLine(s.Name, 40), safeTerminalText(s.Cron), safeTerminalText(s.Timezone), s.Writes, next, last)
}

// sqlScheduleOfDatabase is one row of list --all.
type sqlScheduleOfDatabase struct {
	Database string `json:"database"`
	apiclient.SQLSchedule
}

func listAllSQLSchedules(c dbAccessCall) int {
	ctx := context.Background()
	databases, err := c.client.ListDatabases(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("list databases: %w", err))
	}
	rows := []sqlScheduleOfDatabase{}
	for _, d := range databases {
		list, err := c.client.ListSQLSchedules(ctx, d.Name)
		var denied *apiError
		if errors.As(err, &denied) && (denied.StatusCode == http.StatusForbidden || denied.StatusCode == http.StatusNotFound) {
			_, _ = fmt.Fprintf(c.stderr, "skipped %s: you cannot read its data\n", safeTerminalText(d.Name))
			continue
		}
		if err != nil {
			return c.fail(fmt.Errorf("list scheduled SQL of database %q: %w", d.Name, err))
		}
		for _, s := range list {
			rows = append(rows, sqlScheduleOfDatabase{Database: d.Name, SQLSchedule: s})
		}
	}
	return c.result(rows, func() {
		if len(rows) == 0 {
			_, _ = fmt.Fprintln(c.stdout, "no scheduled SQL")
			return
		}
		tw := tabwriter.NewWriter(termWriter(c.stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "DATABASE\t"+sqlScheduleHeader)
		for _, r := range rows {
			_, _ = fmt.Fprintln(tw, safeTerminalText(r.Database)+"\t"+sqlScheduleLine(r.SQLSchedule))
		}
		_ = tw.Flush()
	})
}

func sqlScheduleTime(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.UTC().Format(time.RFC3339)
}

func runSQLSchedulesAdd(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var req apiclient.CreateSQLScheduleRequest
	var sql, file string
	var write bool
	c, code, ok := parseDBAccess(prog, "databases sql-schedules add", "databases sql-schedules add <database> --name N --cron \"0 3 * * *\" (--sql \"...\" | --sql-file F) [--timezone Z] [--write --confirm <database>] [flags]", args, 1, "a database name", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&req.Name, "name", "", "name for the scheduled statement (1 to 120 characters)")
		fs.StringVar(&req.Cron, "cron", "", "five field cron expression, such as \"0 3 * * *\""+scheduleWordsHelp)
		fs.StringVar(&req.Timezone, "timezone", "UTC", "timezone of the cron expression, such as Europe/Berlin")
		fs.StringVar(&sql, "sql", "", "the statement text")
		fs.StringVar(&file, "sql-file", "", "read the statement from a file (up to 64 KiB)")
		fs.BoolVar(&write, "write", false, "allow a statement that changes data (root only)")
		fs.StringVar(&req.Confirm, "confirm", "", "the database name again, required with --write")
	})
	if !ok {
		return code
	}
	var err error
	if req.SQL, err = resolveSavedSQL(sql, file); err != nil {
		return c.fail(err)
	}
	if strings.TrimSpace(req.Name) == "" || req.Cron == "" {
		return c.fail(errors.New("--name and --cron are required"))
	}
	words, werr := scheduleFromWords("cron", &req.Cron)
	if werr != nil {
		return c.fail(werr)
	}
	create := c.client.CreateSQLSchedule
	if write {
		if req.Confirm != c.rest[0] {
			return c.fail(fmt.Errorf("this statement would change data in %q on every run; add --confirm %s to schedule it", c.rest[0], c.rest[0]))
		}
		create = c.client.CreateSQLWriteSchedule
	}
	s, err := create(context.Background(), c.rest[0], req)
	if err != nil {
		return c.fail(fmt.Errorf("schedule SQL on database %q: %w", c.rest[0], err))
	}
	words.print(stderr, s.Timezone)
	return c.result(s, func() {
		_, _ = fmt.Fprintf(stdout, "scheduled %s (id %s), next run %s\n", oneLine(s.Name, 60), safeTerminalText(s.ID), sqlScheduleTime(s.NextRunAt))
	})
}

func runSQLSchedulesRuns(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var limit int
	var showRows bool
	c, code, ok := parseDBAccess(prog, "databases sql-schedules runs", "databases sql-schedules runs <database> <id> [--limit N] [--rows] [flags]", args, 2, "a database name and a schedule id", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.IntVar(&limit, "limit", 20, "how many runs to show, newest first")
		fs.BoolVar(&showRows, "rows", false, "also print the first rows kept with each run")
	})
	if !ok {
		return code
	}
	runs, err := c.client.ListSQLScheduleRuns(context.Background(), c.rest[0], c.rest[1], limit)
	if err != nil {
		return c.fail(fmt.Errorf("list runs of scheduled SQL %q on database %q: %w", c.rest[1], c.rest[0], err))
	}
	return c.result(runs, func() {
		if len(runs) == 0 {
			_, _ = fmt.Fprintln(stdout, "no runs yet")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "DUE\tSTATUS\tROWS\tTOOK\tREASON")
		for _, r := range runs {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", sqlScheduleTime(&r.DueAt), safeTerminalText(r.Status), sqlRunRows(r), time.Duration(r.DurationMs)*time.Millisecond, oneLine(r.Reason, 160))
		}
		_ = tw.Flush()
		if !showRows {
			return
		}
		for _, r := range runs {
			if r.FirstRows != nil {
				_, _ = fmt.Fprintf(stdout, "\n%s\n", sqlScheduleTime(&r.DueAt))
				printSQLRunSample(stdout, *r.FirstRows)
			}
		}
	})
}

func sqlRunRows(r apiclient.SQLRun) string {
	if r.RowCount == nil {
		return "-"
	}
	n := strconv.Itoa(*r.RowCount)
	if r.Truncated {
		n += "+"
	}
	return n
}

func printSQLRunSample(w io.Writer, s apiclient.SQLRunSample) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
	line := func(n int, cell func(int) string) {
		cells := make([]string, n)
		for i := range cells {
			cells[i] = oneLine(cell(i), 60)
		}
		_, _ = fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
	line(len(s.Columns), func(i int) string { return s.Columns[i] })
	for _, row := range s.Rows {
		line(len(row), func(i int) string {
			if row[i] == nil {
				return "NULL"
			}
			return *row[i]
		})
	}
	_ = tw.Flush()
}

func runSQLSchedulesSwitch(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "databases sql-schedules " + verb
	c, code, ok := parseDBAccess(prog, label, label+" <database> <id> [flags]", args, 2, "a database name and a schedule id", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	change := c.client.PauseSQLSchedule
	if verb == "resume" {
		change = c.client.ResumeSQLSchedule
	}
	s, err := change(context.Background(), c.rest[0], c.rest[1])
	if err != nil {
		return c.fail(fmt.Errorf("%s scheduled SQL %q on database %q: %w", verb, c.rest[1], c.rest[0], err))
	}
	return c.result(s, func() {
		if s.Enabled {
			_, _ = fmt.Fprintf(stdout, "%s is on, next run %s\n", oneLine(s.Name, 60), sqlScheduleTime(s.NextRunAt))
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s is paused: %s\n", oneLine(s.Name, 60), oneLine(s.PausedReason, 160))
	})
}

func runSQLSchedulesDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	c, code, ok := parseDBAccess(prog, "databases sql-schedules delete", "databases sql-schedules delete <database> <id> --yes [flags]", args, 2, "a database name and a schedule id", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&yes, "yes", false, "delete the schedule and its run history; without it the schedule is only shown")
	})
	if !ok {
		return code
	}
	name, id := c.rest[0], c.rest[1]
	if !yes {
		return showSQLScheduleToDelete(c, name, id)
	}
	if err := c.client.DeleteSQLSchedule(context.Background(), name, id); err != nil {
		return c.fail(fmt.Errorf("delete scheduled SQL %q on database %q: %w", id, name, err))
	}
	return c.result(map[string]any{"deleted": true}, func() { _, _ = fmt.Fprintln(stdout, "scheduled SQL deleted") })
}

func showSQLScheduleToDelete(c dbAccessCall, name, id string) int {
	s, err := findSQLSchedule(context.Background(), c, name, id)
	if err != nil {
		return c.fail(err)
	}
	return c.result(map[string]any{"deleted": false, "would_delete": s}, func() {
		_, _ = fmt.Fprintf(c.stdout, "would delete %s with its run history (cron %s, %s):\n  %s\nadd --yes to proceed\n",
			oneLine(s.Name, 60), safeTerminalText(s.Cron), safeTerminalText(s.Timezone), oneLine(s.SQL, 400))
	})
}

func findSQLSchedule(ctx context.Context, c dbAccessCall, name, id string) (apiclient.SQLSchedule, error) {
	rows, err := c.client.ListSQLSchedules(ctx, name)
	if err != nil {
		return apiclient.SQLSchedule{}, fmt.Errorf("list scheduled SQL of database %q: %w", name, err)
	}
	for _, s := range rows {
		if s.ID == id {
			return s, nil
		}
	}
	return apiclient.SQLSchedule{}, newValidationError("no scheduled SQL %q on database %q", id, name)
}
