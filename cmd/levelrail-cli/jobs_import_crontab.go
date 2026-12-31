package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/cronimport"
)

type (
	crontabSkip    = cronimport.Skip
	crontabPlanJob = cronimport.Job
)

type crontabImportResult struct {
	App      string           `json:"app"`
	Timezone string           `json:"timezone"`
	Enabled  bool             `json:"enabled"`
	Jobs     []crontabPlanJob `json:"jobs"`
	Skipped  []crontabSkip    `json:"skipped"`
	EnvNames []string         `json:"env_names"`
	Created  []string         `json:"created"`
	Error    string           `json:"error,omitempty"`
}

type crontabImportOpts struct {
	file, timezone              string
	system, enable, dryRun, yes bool
}

func printCrontabPlan(w io.Writer, res crontabImportResult) {
	// ref: ec0eb77f7840
	state := "disabled"
	if res.Enabled {
		state = "enabled"
	}
	_, _ = fmt.Fprintf(w, "plan for app %q: times are read in %s, new jobs are %s\n", res.App, res.Timezone, state)
	if len(res.Jobs) > 0 {
		tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "NAME\tSCHEDULE\tNEXT RUN\tNOTE\tCOMMAND")
		for _, j := range res.Jobs {
			var notes []string
			if j.Exists {
				notes = append(notes, "exists, skipped")
			}
			if j.CheckPath {
				notes = append(notes, "check this path")
			}
			if j.User != "" {
				notes = append(notes, "ran as "+j.User)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", j.Name, j.Schedule, j.NextRun, orStr(strings.Join(notes, ", "), "-"), j.Command)
		}
		_ = tw.Flush()
		_, _ = fmt.Fprintln(w, `each command runs as sh -c "...", so an image without sh cannot run it`)
	}
	if len(res.Skipped) > 0 {
		_, _ = fmt.Fprintln(w, "not imported:")
		for _, s := range res.Skipped {
			_, _ = fmt.Fprintf(w, "  line %d: %s\n", s.Line, s.Reason)
		}
	}
	if len(res.EnvNames) > 0 {
		_, _ = fmt.Fprintf(w, "environment lines not imported (commands that rely on them may behave differently): %s\n", strings.Join(res.EnvNames, ", "))
	}
}

// crontabServerError keeps the API error's type for exit codes while cleaning its text for the terminal.
type crontabServerError struct {
	what string
	err  error
}

func (e *crontabServerError) Error() string {
	return e.what + ": " + sanitizeServerText(e.err.Error())
}

func (e *crontabServerError) Unwrap() error { return e.err }

func readCrontab(file string, stdin io.Reader) (string, error) {
	if file == "-" {
		b, err := io.ReadAll(stdin)
		if err != nil {
			return "", fmt.Errorf("read crontab from stdin: %w", err)
		}
		return string(b), nil
	}
	b, err := os.ReadFile(file) //nolint:gosec // the user names their own file
	if err != nil {
		return "", fmt.Errorf("read crontab: %w", err)
	}
	return string(b), nil
}

func crontabLocation(timezone string) (*time.Location, error) {
	loc, err := time.LoadLocation(orStr(timezone, "UTC"))
	if err != nil || timezone == "Local" {
		return nil, newValidationError("%q is not a known IANA time zone", timezone)
	}
	return loc, nil
}

func runJobsImportCrontab(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "jobs import-crontab", "print the result as JSON to stdout and nothing else", stderr)
	var o crontabImportOpts
	fs.StringVar(&o.file, "file", "", "crontab file to read, or - for stdin")
	fs.StringVar(&o.timezone, "timezone", "", "IANA time zone of the old server (default UTC)")
	fs.BoolVar(&o.system, "system", false, "the file is in /etc/crontab format, with a user column")
	fs.BoolVar(&o.enable, "enable", false, "create the jobs enabled (default disabled)")
	fs.BoolVar(&o.dryRun, "dry-run", false, "print the plan and create nothing")
	fs.BoolVar(&o.yes, "yes", false, "create without asking")
	fs.Usage = func() { _, _ = fmt.Fprintf(stderr, jobsUsage, prog) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if len(fs.Args()) != 1 || o.file == "" {
		_, _ = fmt.Fprintf(stderr, "%s: jobs import-crontab: needs <app> and --file\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	app := fs.Args()[0]
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	if o.file == "-" && !o.yes && !o.dryRun {
		return fail(newValidationError("reading the crontab from stdin leaves no way to ask: pass --yes or --dry-run"))
	}
	loc, err := crontabLocation(o.timezone)
	if err != nil {
		return fail(err)
	}
	data, err := readCrontab(o.file, stdin)
	if err != nil {
		return fail(err)
	}
	parsed := cronimport.Parse(data, o.system)

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	res, err := crontabPlan(ctx, client, app, parsed, o, loc)
	if err != nil {
		return fail(err)
	}

	pending := slices.DeleteFunc(slices.Clone(res.Jobs), func(j crontabPlanJob) bool { return j.Exists })
	create := !o.dryRun && len(pending) > 0
	human := of.Query == "" && (of.Format == outputTable || of.Format == outputWide)
	switch {
	case human:
		printCrontabPlan(stdout, res)
	case create && !o.yes:
		printCrontabPlan(stderr, res)
	}
	if create {
		if err := confirmAction(stdin, stderr, fmt.Sprintf("Create %d jobs on app %q", len(pending), app), o.yes, "--yes"); err != nil {
			return fail(err)
		}
		err = createCrontabJobs(ctx, client, &res, pending)
	}

	return writeCrontabResult(stdout, stderr, of, jsonOut, res, err, func() { printCrontabOutcome(stdout, prog, res, o) })
}

func crontabPlan(ctx context.Context, client *Client, app string, parsed cronimport.File, o crontabImportOpts, loc *time.Location) (crontabImportResult, error) {
	res := crontabImportResult{App: app, Timezone: loc.String(), Enabled: o.enable, EnvNames: append([]string{}, parsed.Envs...), Created: []string{}}
	info, err := client.GetApp(ctx, app)
	if err != nil {
		return res, &crontabServerError{fmt.Sprintf("get app %q", app), err}
	}
	existing, err := client.ListJobs(ctx, app)
	if err != nil {
		return res, &crontabServerError{fmt.Sprintf("list jobs for %q", app), err}
	}
	plan := cronimport.Options{Timezone: o.timezone, Location: loc, Now: time.Now()}
	for _, v := range info.Volumes {
		plan.Mounts = append(plan.Mounts, v.ContainerPath)
	}
	for _, j := range existing {
		plan.Existing = append(plan.Existing, j.Name)
	}
	res.Jobs, res.Skipped = cronimport.Plan(parsed, plan)
	return res, nil
}

// createCrontabJobs stops at the first refusal; a second run skips what was already created.
func createCrontabJobs(ctx context.Context, client *Client, res *crontabImportResult, pending []crontabPlanJob) error {
	for _, j := range pending {
		_, err := client.CreateJob(ctx, res.App, scheduledTaskRequest{
			Name: j.Name, Schedule: j.Schedule, Timezone: res.Timezone,
			Command: []string{"sh", "-c", j.Command}, Enabled: res.Enabled,
		})
		if err != nil {
			return &crontabServerError{fmt.Sprintf("create job %q (line %d) after %d of %d", j.Name, j.Line, len(res.Created), len(pending)), err}
		}
		res.Created = append(res.Created, j.Name)
	}
	return nil
}

// writeCrontabResult keeps stdout a single document when a run stops partway.
func writeCrontabResult(stdout, stderr io.Writer, of outputFlags, jsonOut bool, res crontabImportResult, runErr error, plain func()) int {
	if runErr != nil {
		res.Error = runErr.Error()
	}
	if code := writeResult(stdout, stderr, of, res, plain); code != exitOK {
		return code
	}
	switch {
	case runErr == nil:
		return exitOK
	case jsonOut:
		return exitCodeForError(runErr)
	}
	return reportError(stdout, stderr, false, runErr)
}

func printCrontabOutcome(w io.Writer, prog string, res crontabImportResult, o crontabImportOpts) {
	switch {
	case o.dryRun:
		_, _ = fmt.Fprintln(w, "dry run: nothing was created")
		return
	case len(res.Created) == 0:
		_, _ = fmt.Fprintln(w, "no jobs were created")
		return
	}
	_, _ = fmt.Fprintf(w, "created %d jobs: %s\n", len(res.Created), strings.Join(res.Created, ", "))
	if res.Enabled {
		return
	}
	_, _ = fmt.Fprintln(w, "they are disabled; turn off the old cron first, then enable them:")
	for _, name := range res.Created {
		_, _ = fmt.Fprintf(w, "  %s jobs enable %s %s\n", prog, sanitizeServerText(res.App), name)
	}
}

// runJobsPreviewCrontab prints the server's own reading of a crontab, the one the dashboard shows.
func runJobsPreviewCrontab(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var file, timezone string
	var system bool
	c, code, ok := parseCLICall(prog, "jobs preview-crontab", fmt.Sprintf(jobsUsage, prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&file, "file", "", "crontab file to read, or - for stdin")
		fs.StringVar(&timezone, "timezone", "", "IANA time zone of the old server (default UTC)")
		fs.BoolVar(&system, "system", false, "the file is in /etc/crontab format, with a user column")
	})
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 1 || file == "" {
		return c.invalid("jobs preview-crontab needs <app> and --file")
	}
	app := c.fs.Args()[0]
	data, err := readCrontab(file, stdin)
	if err != nil {
		return c.fail(err)
	}
	res, err := c.client.PreviewCrontabImport(context.Background(), app, data, timezone, system)
	if err != nil {
		return c.fail(fmt.Errorf("preview crontab for %q: %w", app, err))
	}
	return c.render(res, func() {
		for _, j := range res.Jobs {
			state := ""
			if j.Exists {
				state = "  (exists)"
			}
			_, _ = fmt.Fprintf(stdout, "line %-4d %-20s %s  %s%s\n", j.Line, sanitizeServerText(j.Name), sanitizeServerText(j.Schedule), sanitizeServerText(j.Command), state)
		}
		for _, s := range res.Skipped {
			_, _ = fmt.Fprintf(stdout, "line %-4d skipped: %s\n", s.Line, sanitizeServerText(s.Code))
		}
		_, _ = fmt.Fprintf(stdout, "%d jobs, %d lines skipped (%s). Nothing was created.\n", len(res.Jobs), len(res.Skipped), sanitizeServerText(res.Timezone))
	})
}
