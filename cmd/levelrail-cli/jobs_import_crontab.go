package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// crontabEntry is one line that translates exactly into a job.
type crontabEntry struct {
	line              int
	schedule, command string
	afterCronTZ       int
}

// crontabSkip says why a line is not imported; it never quotes the line, which may hold a password.
type crontabSkip struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type crontabFile struct {
	entries []crontabEntry
	envs    []string
	skipped []crontabSkip
}

var (
	crontabEnvLine    = regexp.MustCompile(`^["']?([A-Za-z_][A-Za-z0-9_]*)["']?\s*=`)
	crontabName       = regexp.MustCompile(`[A-Za-z]+`)
	crontabProgram    = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
	crontabCdPrefix   = regexp.MustCompile(`^cd\s+[A-Za-z0-9_./-]+\s*&&\s*`)
	crontabAbsPath    = regexp.MustCompile("(?:^|[\\s=<>'\"(;|&`])(/[A-Za-z0-9_.-][A-Za-z0-9_./-]*)")
	crontabNameUnsafe = regexp.MustCompile(`[^a-z0-9_-]+`)

	crontabMonths = map[string]string{"jan": "1", "feb": "2", "mar": "3", "apr": "4", "may": "5", "jun": "6", "jul": "7", "aug": "8", "sep": "9", "oct": "10", "nov": "11", "dec": "12"}
	crontabDays   = map[string]string{"sun": "0", "mon": "1", "tue": "2", "wed": "3", "thu": "4", "fri": "5", "sat": "6"}
)

// parseCrontab reads a user crontab, or with system the /etc/crontab format with its user column.
func parseCrontab(data string, system bool) crontabFile {
	// ref: ec0eb77f7840
	var out crontabFile
	cronTZ := 0
	for i, raw := range strings.Split(data, "\n") {
		n := i + 1
		line := strings.TrimSpace(sanitizeServerText(raw))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := crontabEnvLine.FindStringSubmatch(line); m != nil {
			if !slices.Contains(out.envs, m[1]) {
				out.envs = append(out.envs, m[1])
			}
			if m[1] == "CRON_TZ" {
				cronTZ = n
			}
			continue
		}
		schedule, command, reason := parseCrontabLine(line, system)
		if reason != "" {
			out.skipped = append(out.skipped, crontabSkip{Line: n, Reason: reason})
			continue
		}
		out.entries = append(out.entries, crontabEntry{line: n, schedule: schedule, command: command, afterCronTZ: cronTZ})
	}
	return out
}

func cutCrontabField(s string) (field, rest string) {
	i := strings.IndexByte(s, ' ')
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimSpace(s[i:])
}

// parseCrontabLine returns the schedule and shell command, or the reason the line cannot be translated.
func parseCrontabLine(line string, system bool) (schedule, command, reason string) {
	var rest string
	if strings.HasPrefix(line, "@") {
		schedule, rest = cutCrontabField(line)
		if strings.EqualFold(schedule, "@reboot") {
			return "", "", "@reboot has no counterpart: jobs run on a schedule only"
		}
	} else {
		var fields [5]string
		rest = line
		for i := range fields {
			fields[i], rest = cutCrontabField(rest)
		}
		fields[3] = replaceCrontabNames(fields[3], crontabMonths)
		fields[4] = replaceCrontabNames(fields[4], crontabDays)
		if crontabStepDayMismatch(fields[2], fields[4]) {
			return "", "", "a */step day field combined with another day field means something else in jobs"
		}
		schedule = strings.TrimSpace(strings.Join(fields[:], " "))
	}
	if _, err := cronexpr.Parse(schedule); err != nil {
		return "", "", "the schedule is not supported"
	}
	if system {
		_, rest = cutCrontabField(rest)
	} else if first, _ := cutCrontabField(rest); first == "root" {
		return "", "", "the command starts with a user column: pass --system"
	}
	if rest == "" {
		return "", "", "no command found"
	}
	command, ok := unescapeCrontabPercent(rest)
	if !ok {
		return "", "", "an unescaped % feeds input to the command, which jobs cannot do"
	}
	return schedule, command, ""
}

func replaceCrontabNames(field string, names map[string]string) string {
	return crontabName.ReplaceAllStringFunc(field, func(w string) string {
		if v, ok := names[strings.ToLower(w)]; ok {
			return v
		}
		return w
	})
}

// cron ANDs the two day fields when either starts with "*"; the job scheduler only does for a bare "*".
func crontabStepDayMismatch(dom, dow string) bool {
	if dom == "*" || dow == "*" {
		return false
	}
	return strings.HasPrefix(dom, "*") || strings.HasPrefix(dow, "*")
}

func unescapeCrontabPercent(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == '%':
			i++
		case s[i] == '%':
			return "", false
		}
		b.WriteByte(s[i])
	}
	return b.String(), true
}

// crontabJobName is stable across runs and takes only the program name, so arguments never reach it.
func crontabJobName(schedule, command string) string {
	first, _ := cutCrontabField(crontabCdPrefix.ReplaceAllString(command, ""))
	program := "cron"
	if crontabProgram.MatchString(first) {
		program = strings.Trim(crontabNameUnsafe.ReplaceAllString(strings.ToLower(path.Base(first)), "-"), "-_")
	}
	if program == "" {
		program = "cron"
	}
	sum := sha256.Sum256([]byte(schedule + "\x00" + command))
	suffix := "-" + hex.EncodeToString(sum[:4])
	const maxName = 63
	return program[:min(len(program), maxName-len(suffix))] + suffix
}

// crontabPathOutside reports an absolute path the container is unlikely to have.
func crontabPathOutside(command string, volumes []apiclient.AppVolumeResource) bool {
	for _, m := range crontabAbsPath.FindAllStringSubmatch(command, -1) {
		p := path.Clean(m[1])
		if strings.HasPrefix(p, "/dev/") {
			continue
		}
		inside := slices.ContainsFunc(volumes, func(v apiclient.AppVolumeResource) bool {
			root := path.Clean(v.ContainerPath)
			return p == root || strings.HasPrefix(p, strings.TrimSuffix(root, "/")+"/")
		})
		if !inside {
			return true
		}
	}
	return false
}

type crontabPlanJob struct {
	Line      int    `json:"line"`
	Name      string `json:"name"`
	Schedule  string `json:"schedule"`
	NextRun   string `json:"next_run"`
	Command   string `json:"command"`
	CheckPath bool   `json:"check_path,omitempty"`
	Exists    bool   `json:"exists,omitempty"`
}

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

// buildCrontabPlan turns parsed lines into named jobs, marking existing ones and reporting the rest.
func buildCrontabPlan(parsed crontabFile, o crontabImportOpts, loc *time.Location, now time.Time, volumes []apiclient.AppVolumeResource, existing []scheduledTaskResource) ([]crontabPlanJob, []crontabSkip) {
	jobs, skipped := []crontabPlanJob{}, append([]crontabSkip{}, parsed.skipped...)
	seen := map[string]int{}
	for _, e := range parsed.entries {
		skip := func(reason string) { skipped = append(skipped, crontabSkip{Line: e.line, Reason: reason}) }
		if e.afterCronTZ > 0 && o.timezone == "" {
			skip(fmt.Sprintf("CRON_TZ is set on line %d: pass --timezone with that zone", e.afterCronTZ))
			continue
		}
		sched, err := cronexpr.Parse(e.schedule)
		if err != nil {
			skip("the schedule is not supported")
			continue
		}
		next := cronexpr.NextInLocation(sched, now, loc)
		if next.IsZero() {
			skip("the schedule never runs")
			continue
		}
		name := crontabJobName(e.schedule, e.command)
		if first, ok := seen[name]; ok {
			skip(fmt.Sprintf("same schedule and command as line %d", first))
			continue
		}
		seen[name] = e.line
		jobs = append(jobs, crontabPlanJob{
			Line: e.line, Name: name, Schedule: e.schedule, NextRun: next.Format(time.RFC3339), Command: e.command,
			CheckPath: crontabPathOutside(e.command, volumes),
			Exists:    slices.ContainsFunc(existing, func(j scheduledTaskResource) bool { return j.Name == name }),
		})
	}
	slices.SortFunc(skipped, func(a, b crontabSkip) int { return a.Line - b.Line })
	return jobs, skipped
}

func printCrontabPlan(w io.Writer, res crontabImportResult) {
	state := "disabled"
	if res.Enabled {
		state = "enabled"
	}
	_, _ = fmt.Fprintf(w, "plan for app %q: times are read in %s, new jobs are %s\n", res.App, res.Timezone, state)
	if len(res.Jobs) > 0 {
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "NAME\tSCHEDULE\tNEXT RUN\tNOTE\tCOMMAND")
		for _, j := range res.Jobs {
			var notes []string
			if j.Exists {
				notes = append(notes, "exists, skipped")
			}
			if j.CheckPath {
				notes = append(notes, "check this path")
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
	parsed := parseCrontab(data, o.system)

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

func crontabPlan(ctx context.Context, client *Client, app string, parsed crontabFile, o crontabImportOpts, loc *time.Location) (crontabImportResult, error) {
	res := crontabImportResult{App: app, Timezone: loc.String(), Enabled: o.enable, EnvNames: append([]string{}, parsed.envs...), Created: []string{}}
	info, err := client.GetApp(ctx, app)
	if err != nil {
		return res, &crontabServerError{fmt.Sprintf("get app %q", app), err}
	}
	existing, err := client.ListJobs(ctx, app)
	if err != nil {
		return res, &crontabServerError{fmt.Sprintf("list jobs for %q", app), err}
	}
	res.Jobs, res.Skipped = buildCrontabPlan(parsed, o, loc, time.Now(), info.Volumes, existing)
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
	if code := writeScheduledTaskResult(stdout, stderr, of, res, plain); code != exitOK {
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
