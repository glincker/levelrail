package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/pipeline"
)

// kvFlag collects repeated key=value flags.
type kvFlag map[string]string

func (k kvFlag) String() string { return fmt.Sprint(map[string]string(k)) }

func (k kvFlag) Set(v string) error {
	key, val, ok := strings.Cut(v, "=")
	if !ok || key == "" {
		return fmt.Errorf("expected key=value, got %q", v)
	}
	k[key] = val
	return nil
}

func pipelinesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s pipelines list <app> [flags]                       list an app's pipelines
  %[1]s pipelines get <app> <name> [flags]                 show one pipeline and its definition
  %[1]s pipelines validate <file> [--json]                 validate a pipeline file locally (no API call); lint is the same command
  %[1]s pipelines lint <file> --app A | --project ID | --instance   also warn about unknown on.pipeline names
  %[1]s pipelines edit --file F --op JSON [--op JSON]... [flags]   apply structural edits and print the new YAML, keeping comments; ops: add_job, remove_job, rename_job, add_need, remove_need, set_stage, set_placement, add_step, remove_step, move_step
  %[1]s pipelines scoped <verb> --instance|--project <id>   pipelines without an app: list, get, save <file>, delete, run, runs, run-get, logs [--follow], cancel [--job KEY], rerun, approve, retry [--job KEY], release [--reject], artifacts [--download JOB] [--out FILE]
  %[1]s pipelines project list|apply|delete <project> ...  pipelines kept at project level; apply copies one onto an app of the project
  %[1]s pipelines project retention <project> [--keep-runs N] [--keep-days N] [--clear]   show or set how many runs and days of artifacts the project keeps
  %[1]s pipelines run-local <file> [job] [--dir D] [--env-file F] [--secret NAME[=V]]... [--param k=v]...   run jobs in local Docker (no API call)
  %[1]s pipelines import github|gitea|forgejo|woodpecker|drone|gitlab|jenkins <file or dir> [--out dir] [--strict] [--image I] [--force] [--json]   convert GitHub Actions, Gitea, Forgejo, Woodpecker, Drone, GitLab CI or Jenkins files locally (no API call)
  %[1]s pipelines save <app> <file-or-repo-dir> [--name N] [--paths G,...] [--paths-ignore G,...] [--report-status=false] [flags]   create or update pipelines from a file, or every file in a repo's pipeline directory
  %[1]s pipelines delete <app> <name> [flags]              delete a pipeline
  %[1]s pipelines run <app> <name> [--ref R] [--sha S] [--param k=v]... [--follow | --watch] [flags]   --watch prints each job and step status change; --input is the older spelling of --param
  %[1]s pipelines runs <app> [<run-id>] [--pipeline N] [--limit N] [flags]   list runs, or show one run's jobs and steps
  %[1]s pipelines runs --all [--status S] [--app A] [--trigger T] [--pipeline N] [--limit N] [flags]   list runs across every app
  %[1]s pipelines logs <app>|--instance|--project ID <run-id> [--job KEY] [--follow] [flags]
  %[1]s pipelines cancel <app>|--instance|--project ID <run-id> [--job KEY] [flags]   cancel the run, or one job and what depends on it
  %[1]s pipelines retry <app>|--instance|--project ID <run-id> [--failed | --job KEY] [--follow] [flags]   re-run failed jobs, or one job, and what depends on them
  %[1]s pipelines rerun <app>|--instance|--project ID <run-id> [--follow] [flags]   start a new run that repeats every job
  %[1]s pipelines approve <app>|--instance|--project ID <run-id> [--reject] [--comment TEXT] [--approval ID] [flags]   decide approval gates, or release a run held for approval
  %[1]s pipelines sync <app> [--repo-truth=true|false] [flags]   sync pipeline files from the repository now, or set repository as source of truth
  %[1]s pipelines artifacts <app>|--instance|--project ID <run-id> [--download JOB] [--out FILE] [flags]   list a run's stored artifacts, or download one job's archive
  %[1]s pipelines cache <app> [--clear] [flags]            show the step cache entries of an app, or clear them
  %[1]s pipelines cache-volumes [--prune [--apply]] [flags]  list job cache volumes, or evict down to the cap (dry run unless --apply)
  %[1]s pipelines triggers <app> [flags]                   why recent git events did or did not start runs
  %[1]s pipelines triggers <app> <pipeline> [--enable [--hmac]|--disable|--rotate|--delete|--deliveries|--replay ID] [flags]   manage the pipeline's inbound webhook trigger
  %[1]s pipelines templates [<id>] [--out FILE] [--create APP [--name N]] [flags]   list the starter pipelines, print one, write it to a file, or save it on an app
  %[1]s pipelines fixes <app> <run-id> [--apply KIND --job J [--rerun]] [flags]   known-error fixes for a failed run, or apply an automatic one
  %[1]s pipelines fix-request <app> <run-id> [--show] [flags]   assemble the failing step log tail, definition and commit for an agent
  %[1]s pipelines insights <app> <pipeline> [flags]        per-job failure rate, p50 time, flaky jobs, and the latest run's timing diff
  %[1]s pipelines tests <app> <pipeline> [--flaky | --new-failures | --test ID [--mute --reason R --days N] | --unmute ID] [--ref R] [--job KEY] [--search S] [--limit N] [--offset N] [flags]   per test history, flaky tests, new failures and mutes
  %[1]s pipelines oidc [flags]                             whether pipeline jobs can mint OIDC tokens, and the JWKS URL to wire to a cloud provider
  %[1]s pipelines oidc rotate-key [--retire-after D] [flags]   rotate the OIDC signing key; the old key stays published in the JWKS until it retires

Pipelines live in the control plane per app, or in the repository under a
pipeline directory. Run "%[1]s pipelines <subcommand> -h" for its flags.
`, prog)
}

func runPipelines(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, pipelinesUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, pipelinesUsage(prog))
		return exitOK
	case "list":
		return runPipelinesList(prog, rest, stdout, stderr, lookupEnv)
	case "get":
		return runPipelinesGet(prog, rest, stdout, stderr, lookupEnv)
	case "validate", "lint":
		return runPipelinesValidate(prog, rest, stdout, stderr, lookupEnv)
	case "edit":
		return runPipelinesEdit(prog, rest, stdout, stderr, lookupEnv)
	case "scoped":
		return runPipelinesScoped(prog, rest, stdout, stderr, lookupEnv)
	case "project":
		return runPipelinesProject(prog, rest, stdout, stderr, lookupEnv)
	case "run-local":
		return runPipelinesRunLocal(prog, rest, stdout, stderr, lookupEnv)
	case "import":
		return runPipelinesImport(prog, rest, stdout, stderr, lookupEnv)
	case "save":
		return runPipelinesSave(prog, rest, stdout, stderr, lookupEnv)
	case "delete":
		return runPipelinesDelete(prog, rest, stdout, stderr, lookupEnv)
	case "run":
		return runPipelinesRun(prog, rest, stdout, stderr, lookupEnv)
	case "runs":
		return runPipelinesRuns(prog, rest, stdout, stderr, lookupEnv)
	case "logs":
		return runPipelinesLogs(prog, rest, stdout, stderr, lookupEnv)
	case "cancel":
		return runPipelinesCancel(prog, rest, stdout, stderr, lookupEnv)
	case "rerun":
		return runPipelinesRerun(prog, rest, stdout, stderr, lookupEnv)
	case "retry":
		return runPipelinesRetry(prog, rest, stdout, stderr, lookupEnv)
	case "approve":
		return runPipelinesApprove(prog, rest, stdout, stderr, lookupEnv)
	case "checks":
		return runPipelinesChecks(prog, rest, stdout, stderr, lookupEnv)
	case "sync":
		return runPipelinesSync(prog, rest, stdout, stderr, lookupEnv)
	case "artifacts":
		return runPipelinesArtifacts(prog, rest, stdout, stderr, lookupEnv)
	case "cache-volumes":
		return runPipelinesCacheVolumes(prog, rest, stdout, stderr, lookupEnv)
	case "cache":
		return runPipelinesCache(prog, rest, stdout, stderr, lookupEnv)
	case "triggers":
		if countPositionals(rest) >= 2 {
			return runPipelinesWebhook(prog, rest, stdout, stderr, lookupEnv)
		}
		return runPipelinesTriggers(prog, rest, stdout, stderr, lookupEnv)
	case "templates":
		return runPipelinesTemplates(prog, rest, stdout, stderr, lookupEnv)
	case "fixes":
		return runPipelinesFixes(prog, rest, stdout, stderr, lookupEnv)
	case "fix-request":
		return runPipelinesFixRequest(prog, rest, stdout, stderr, lookupEnv)
	case "insights":
		return runPipelinesInsights(prog, rest, stdout, stderr, lookupEnv)
	case "tests":
		return runPipelinesTests(prog, rest, stdout, stderr, lookupEnv)
	case "oidc":
		return runPipelinesOIDC(prog, rest, stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown pipelines subcommand %q\n\n%s", prog, args[0], pipelinesUsage(prog))
	return exitUsage
}

type pipelineCmd struct {
	fs     *flag.FlagSet
	ptrs   apiFlagPtrs
	prog   string
	label  string
	stdout io.Writer
	stderr io.Writer
}

func newPipelineCmd(prog, label, jsonHelp string, stdout, stderr io.Writer) *pipelineCmd {
	fs, t, a, p, j, o, q := apiFlagSet(prog, label, jsonHelp, stderr)
	c := &pipelineCmd{fs: fs, ptrs: apiFlagPtrs{t, a, p, j, o, q}, prog: prog, label: label, stdout: stdout, stderr: stderr}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pipelinesUsage(prog)) }
	return c
}

// parse resolves flags and exactly n positional arguments (or between
// min and max when they differ), returning a ready API client.
func (c *pipelineCmd) parse(args []string, minArgs, maxArgs int, lookupEnv func(string) (string, bool)) (client *Client, pos []string, of outputFlags, jsonOut bool, code int, ok bool) {
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(c.fs, args, c.ptrs, c.prog, c.stderr)
	if !ok {
		return nil, nil, of, jsonOut, code, false
	}
	pos = c.fs.Args()
	if len(pos) < minArgs || len(pos) > maxArgs {
		_, _ = fmt.Fprintf(c.stderr, "%s: %s takes %d to %d arguments\n\n", c.prog, c.label, minArgs, maxArgs)
		c.fs.Usage()
		return nil, nil, of, jsonOut, exitUsage, false
	}
	return apiClientFromFlags(c.prog, apiURL, token, profile, lookupEnv), pos, of, jsonOut, exitOK, true
}

func (c *pipelineCmd) write(of outputFlags, value any, human func()) int {
	return writeScheduledTaskResult(c.stdout, c.stderr, of, value, human)
}

func runPipelinesList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines list", "print pipelines as JSON", stdout, stderr)
	client, pos, of, jsonOut, code, ok := c.parse(args, 1, 1, lookupEnv)
	if !ok {
		return code
	}
	list, err := client.ListPipelines(context.Background(), pos[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list pipelines for app %q: %w", pos[0], err))
	}
	return c.write(of, list, func() {
		printPipelineList(stdout, list, "pipelines save "+shellWord(pos[0])+" <file-or-repo-dir>")
	})
}

func printPipelineList(out io.Writer, list []apiclient.PipelineResource, saveHint string) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, emptyNextStep("pipelines", saveHint))
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tENABLED\tTRIGGERS\tJOBS\tLAST RUN")
	for _, p := range list {
		last := "never"
		if p.LastRun != nil {
			last = fmt.Sprintf("#%d %s", p.LastRun.Number, p.LastRun.Status)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%t\t%s\t%d\t%s\n", p.Name, p.Enabled, strings.Join(p.Triggers, ","), p.Jobs, last)
	}
	_ = tw.Flush()
}

func runPipelinesValidate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines validate", "print the validation result as JSON", stdout, stderr)
	app := c.fs.String("app", "", "also warn when on.pipeline names no pipeline of this app")
	project := c.fs.String("project", "", "like --app, against the pipelines of this project id")
	instance := c.fs.Bool("instance", false, "like --app, against the instance pipelines")
	token, apiURL, profile, jsonOut, _, code, ok := parseAPIFlags(c.fs, args, c.ptrs, c.prog, c.stderr)
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: pipelines validate requires exactly one file\n", prog)
		return exitUsage
	}
	file := c.fs.Arg(0)
	data, err := pipeline.ReadFile(file)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	def, issues := pipeline.Lint(data)
	// Only a named owner needs the server; a plain lint stays offline.
	if def != nil && def.On.Pipeline != nil && (*app != "" || *project != "" || *instance) {
		client := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
		known, err := pipelineNames(context.Background(), client, *app, *project)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list pipelines: %w", err))
		}
		issues = append(issues, pipeline.UnknownUpstreams(data, def, known)...)
	}
	failed := pipeline.HasErrors(issues)
	if jsonOut {
		if issues == nil {
			issues = []pipeline.Issue{}
		}
		_ = writeJSONValue(stdout, map[string]any{"valid": !failed, "issues": issues})
	} else if len(issues) == 0 {
		_, _ = fmt.Fprintf(stdout, "%s is valid\n", file)
	} else {
		for _, i := range issues {
			_, _ = fmt.Fprintf(stderr, "%s:%s [%s %s]\n", file, i, i.Severity, i.Rule)
		}
	}
	if failed {
		return exitValidation
	}
	return exitOK
}

// pipelineNames lists the saved pipeline names of one owner; no app and no project means the instance.
func pipelineNames(ctx context.Context, client *Client, app, project string) ([]string, error) {
	var list []apiclient.PipelineResource
	var err error
	if app != "" {
		list, err = client.ListPipelines(ctx, app)
	} else {
		list, err = client.ListScopedPipelines(ctx, apiclient.PipelineScope{Project: project})
	}
	names := make([]string, 0, len(list))
	for _, p := range list {
		names = append(names, p.Name)
	}
	return names, err
}

func runPipelinesSave(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines save", "print the saved pipelines as JSON", stdout, stderr)
	name := c.fs.String("name", "", "pipeline name for a single file (default: the file's name field)")
	project := c.fs.Bool("project", false, "the first argument is a project id: save at project level instead of on an app")
	var paths, ignore csvListFlag
	var report bool
	c.fs.Var(&paths, "paths", "run push and pull_request triggers only when a changed file matches these globs (comma separated, ** supported); empty clears the filter")
	c.fs.Var(&ignore, "paths-ignore", "skip runs when every changed file matches these globs (comma separated); empty clears the filter")
	c.fs.BoolVar(&report, "report-status", true, "post run state back to the git forge as a commit status")
	client, pos, of, jsonOut, code, ok := c.parse(args, 2, 2, lookupEnv)
	if !ok {
		return code
	}
	if *project {
		return savePipelinesToProject(c, client, pos, *name, jsonOut, of)
	}
	var edit filterEdit
	c.fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "paths":
			v := []string(paths)
			edit.paths = &v
		case "paths-ignore":
			v := []string(ignore)
			edit.ignore = &v
		case "report-status":
			edit.report = &report
		}
	})
	ctx := context.Background()
	files := []string{pos[1]}
	if info, err := os.Stat(pos[1]); err == nil && info.IsDir() { //nolint:gosec // operator-supplied local path on their own CLI
		brandName, _ := client.BrandShortName(ctx)
		found, derr := pipeline.Discover(pos[1], brandName)
		if derr != nil || len(found) == 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("no pipeline files found under %s", pos[1]))
		}
		files, *name = found, ""
	}
	var saved []apiclient.PipelineResource
	for _, f := range files {
		p, err := savePipelineFile(ctx, client, pos[0], f, *name, edit, stderr)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		saved = append(saved, p)
	}
	return c.write(of, saved, func() {
		for _, p := range saved {
			_, _ = fmt.Fprintf(stdout, "pipeline %q saved for app %q\n", p.Name, pos[0])
		}
	})
}

// filterEdit carries the path filter and status reporting flags of
// "pipelines save"; a nil field leaves the file's own setting alone.
type filterEdit struct {
	paths, ignore *[]string
	report        *bool
}

func (e filterEdit) apply(data []byte) ([]byte, error) {
	var paths, ignore []string
	if e.paths != nil {
		paths = append([]string{}, *e.paths...)
	}
	if e.ignore != nil {
		ignore = append([]string{}, *e.ignore...)
	}
	if e.paths == nil && e.ignore == nil && e.report == nil {
		return data, nil
	}
	out, err := pipeline.ApplyFilters(data, paths, ignore, e.report)
	if err != nil {
		return nil, newValidationError("%v", err)
	}
	return out, nil
}

func savePipelineFile(ctx context.Context, client *Client, app, path, nameOverride string, edit filterEdit, stderr io.Writer) (apiclient.PipelineResource, error) {
	data, err := pipeline.ReadFile(path)
	if err != nil {
		return apiclient.PipelineResource{}, err
	}
	if data, err = edit.apply(data); err != nil {
		return apiclient.PipelineResource{}, fmt.Errorf("%s: %w", path, err)
	}
	def, issues := pipeline.Validate(data)
	if len(issues) > 0 {
		for _, i := range issues {
			_, _ = fmt.Fprintf(stderr, "%s:%s\n", path, i)
		}
		return apiclient.PipelineResource{}, newValidationError("%s is not a valid pipeline", path)
	}
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	pname := firstNonEmptyString(nameOverride, def.Name, stem)
	req := apiclient.PipelineSaveRequest{Name: pname, YAML: string(data)}
	saved, err := client.UpdatePipeline(ctx, app, pname, req)
	if err != nil && isNotFound(err) {
		saved, err = client.CreatePipeline(ctx, app, req)
	}
	if err != nil {
		return apiclient.PipelineResource{}, fmt.Errorf("save pipeline %q: %w", pname, err)
	}
	return saved, nil
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func isHeldForApproval(err error) bool {
	var ae *apiclient.APIError
	return errors.As(err, &ae) && ae.Code == apiclient.CodeHeldForApproval
}

func isNotFound(err error) bool {
	var ae *apiclient.APIError
	return errors.As(err, &ae) && ae.StatusCode == 404
}

func runPipelinesDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines delete", "print the result as JSON", stdout, stderr)
	yes := c.fs.Bool("yes", false, "delete without asking for confirmation")
	client, pos, of, jsonOut, code, ok := c.parse(args, 2, 2, lookupEnv)
	if !ok {
		return code
	}
	if err := confirmOnTerminal(os.Stdin, stderr, fmt.Sprintf("Delete pipeline %q", pos[1]), *yes); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := client.DeletePipeline(context.Background(), pos[0], pos[1]); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete pipeline %q: %w", pos[1], err))
	}
	return c.write(of, map[string]string{"deleted": pos[1]}, func() { _, _ = fmt.Fprintf(stdout, "pipeline %q deleted\n", pos[1]) })
}

func runPipelinesGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines get", "print the pipeline as JSON", stdout, stderr)
	client, pos, of, jsonOut, code, ok := c.parse(args, 2, 2, lookupEnv)
	if !ok {
		return code
	}
	p, err := client.GetPipeline(context.Background(), pos[0], pos[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get pipeline %q: %w", pos[1], err))
	}
	return c.write(of, p, func() {
		_, _ = fmt.Fprintf(stdout, "name:     %s\nenabled:  %t\nsource:   %s\njobs:     %d\n", safeTerminalText(p.Name), p.Enabled, safeTerminalText(p.Source), p.Jobs)
		if p.YAML != "" {
			_, _ = fmt.Fprintln(stdout)
			for _, line := range strings.Split(strings.TrimRight(p.YAML, "\n"), "\n") {
				_, _ = fmt.Fprintln(stdout, safeTerminalText(line))
			}
		}
	})
}

var watchInterval time.Duration

func runPipelinesRun(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines run", "print the started run as JSON", stdout, stderr)
	ref := c.fs.String("ref", "", "git ref the run reports, e.g. refs/heads/main")
	sha := c.fs.String("sha", "", "commit SHA to check out and tag builds with")
	follow := c.fs.Bool("follow", false, "stream the run's logs until it finishes")
	watch := c.fs.Bool("watch", false, "print job and step status changes until the run finishes")
	c.fs.DurationVar(&watchInterval, "interval", time.Second, "how often --watch reads the run")
	inputs := kvFlag{}
	c.fs.Var(inputs, "param", "run parameter as key=value (repeatable)")
	c.fs.Var(inputs, "input", "older spelling of --param")
	client, pos, of, jsonOut, code, ok := c.parse(args, 2, 2, lookupEnv)
	if !ok {
		return code
	}
	run, err := client.StartPipelineRun(context.Background(), pos[0], pos[1], apiclient.PipelineStartRequest{Ref: *ref, SHA: *sha, Inputs: inputs})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start pipeline %q: %w", pos[1], err))
	}
	if code := c.write(of, run, func() { _, _ = fmt.Fprintf(stdout, "run #%d started (%s)\n", run.Number, run.ID) }); code != exitOK || (!*follow && !*watch) {
		return code
	}
	if *watch {
		return watchPipelineRun(prog, client, pos[0], run.ID, stdout, stderr, jsonOut)
	}
	return followPipelineRun(prog, client, pos[0], run.ID, "", stdout, stderr, jsonOut)
}

func followPipelineRun(prog string, client *Client, app, runID, job string, stdout, stderr io.Writer, jsonOut bool) int {
	return followPipelineRunWith(prog, client, app, runID, stdout, stderr, jsonOut, func(ctx context.Context, on func(apiclient.PipelineStreamEvent) error) error {
		return client.StreamPipelineRunEvents(ctx, app, runID, job, on)
	})
}

func followPipelineRunWith(prog string, client *Client, app, runID string, stdout, stderr io.Writer, jsonOut bool, stream func(context.Context, func(apiclient.PipelineStreamEvent) error) error) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := stream(ctx, newFollowRenderer(stdout, jsonOut).handle)
	if err != nil && ctx.Err() == nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("stream logs: %w", err))
	}
	if ctx.Err() != nil {
		if !jsonOut {
			_, _ = fmt.Fprintf(stdout, "stopped following, the run keeps going. cancel it with: %s pipelines cancel %s %s\n", prog, runRefArgs(app), runID)
		}
		return exitOK
	}
	final, gerr := client.GetPipelineRun(context.Background(), app, runID)
	if gerr != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read final run state: %w", gerr))
	}
	if !jsonOut {
		_, _ = fmt.Fprintf(stdout, "run #%d %s: %s\n", final.Number, final.Status, final.Reason)
	}
	if final.Status == "failed" || final.Status == "cancelled" {
		return exitNetwork
	}
	return exitOK
}

func runPipelinesRuns(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines runs", "print runs as JSON", stdout, stderr)
	name := c.fs.String("pipeline", "", "only runs of this pipeline")
	limit := c.fs.Int("limit", 20, "maximum runs to list")
	allFlags := addPipelineRunsAllFlags(c)
	client, pos, of, jsonOut, code, ok := c.parse(args, 0, 2, lookupEnv)
	if !ok {
		return code
	}
	if *allFlags.all {
		if len(pos) > 0 {
			_, _ = fmt.Fprintf(stderr, "%s: pipelines runs --all takes no app argument, use --app to filter\n", prog)
			return exitUsage
		}
		return c.listAllRuns(client, allFlags, *name, *limit, of, jsonOut)
	}
	if len(pos) == 0 {
		_, _ = fmt.Fprintf(stderr, "%s: pipelines runs needs an app name, or --all for every app\n\n", prog)
		c.fs.Usage()
		return exitUsage
	}
	ctx := context.Background()
	if len(pos) == 2 {
		run, err := client.GetPipelineRun(ctx, pos[0], pos[1])
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get run %q: %w", pos[1], err))
		}
		return c.write(of, run, func() { printPipelineRun(stdout, run) })
	}
	runs, err := client.ListPipelineRuns(ctx, pos[0], *name, *limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list runs for app %q: %w", pos[0], err))
	}
	return c.write(of, runs, func() { printPipelineRunTable(stdout, runs) })
}

func printPipelineRunTable(out io.Writer, runs []apiclient.PipelineRunResource) {
	if len(runs) == 0 {
		_, _ = fmt.Fprintln(out, "no runs")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tPIPELINE\t#\tSTATUS\tTRIGGER\tREF\tSTARTED\tREPORTED\tREASON")
	for _, r := range runs {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.PipelineName, r.Number, r.Status, triggerSummary(r), r.Ref, r.CreatedAt.Local().Format(time.DateTime), reportSummary(r.Report), r.Reason)
	}
	_ = tw.Flush()
}

func triggerSummary(r apiclient.PipelineRunResource) string {
	if r.Upstream != nil {
		return r.Trigger + " (" + r.Upstream.Pipeline + ")"
	}
	if r.Alert != nil {
		return r.Trigger + " (" + r.Alert.Rule + ")"
	}
	return r.Trigger
}

// reportSummary is the one-word outcome of a run's forge status post.
func reportSummary(r *apiclient.PipelineReport) string {
	switch {
	case r == nil:
		return "-"
	case r.Warning != "":
		return "warning"
	case r.State != "":
		return r.Provider + ":" + r.State
	}
	return "-"
}

func printPipelineRun(out io.Writer, r apiclient.PipelineRunResource) {
	_, _ = fmt.Fprintf(out, "run #%d of %s: %s (%s)\n", r.Number, r.PipelineName, r.Status, r.Reason)
	_, _ = fmt.Fprintf(out, "  trigger: %s %s\n", r.Trigger, r.Actor)
	if r.Upstream != nil {
		_, _ = fmt.Fprintf(out, "  started by: %s (run %s)\n", r.Upstream.Pipeline, r.Upstream.RunID)
	}
	if r.Alert != nil {
		_, _ = fmt.Fprintf(out, "  started by alert: %s (%s)\n", r.Alert.Rule, r.Alert.Severity)
	}
	if r.CostMicros > 0 {
		_, _ = fmt.Fprintf(out, "  est. cost: %s (%.1f compute min)\n", formatCostMicros(r.CostMicros), float64(r.ComputeSeconds)/60)
	}
	for _, k := range sortedKeys(r.Inputs) {
		_, _ = fmt.Fprintf(out, "  param %s=%s\n", k, r.Inputs[k])
	}
	if r.Report != nil {
		if r.Report.Warning != "" {
			_, _ = fmt.Fprintf(out, "  forge status: %s\n", r.Report.Warning)
		} else if r.Report.State != "" {
			_, _ = fmt.Fprintf(out, "  reported to %s as %s: %s\n", r.Report.Provider, r.Report.State, r.Report.URL)
		}
	}
	for _, j := range r.Jobs {
		_, _ = fmt.Fprintf(out, "  job %s: %s %s\n", j.Key, j.Status, j.Reason)
		for _, s := range j.Steps {
			_, _ = fmt.Fprintf(out, "    %d. %s [%s]: %s %s\n", s.Index, s.Name, s.Kind, s.Status, s.Reason)
		}
		printTestReport(out, j.TestReport)
	}
	for _, a := range r.Approvals {
		state := firstNonEmptyString(a.Decision, "pending")
		_, _ = fmt.Fprintf(out, "  approval %d (%s, needs %s): %s\n", a.ID, a.Job, a.RequiredAbility, state)
	}
}

func runPipelinesLogs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines logs", "print log lines as JSON", stdout, stderr)
	job := c.fs.String("job", "", "only this job key")
	follow := c.fs.Bool("follow", false, "keep streaming until the run finishes")
	client, pos, of, jsonOut, code, ok := c.parseRun(args, lookupEnv)
	if !ok {
		return code
	}
	if *follow {
		return followPipelineRun(prog, client, pos[0], pos[1], *job, stdout, stderr, jsonOut)
	}
	lines, err := client.ListPipelineRunLogs(context.Background(), pos[0], pos[1], *job, 0, 5000)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get logs: %w", err))
	}
	return c.write(of, lines, func() {
		for _, l := range lines {
			_, _ = fmt.Fprintf(stdout, "[%s] %s\n", l.Job, safeLogText(l.Line))
		}
	})
}

func runPipelinesApprove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines approve", "print the result as JSON", stdout, stderr)
	reject := c.fs.Bool("reject", false, "reject the gate instead of approving it")
	comment := c.fs.String("comment", "", "comment recorded with the decision")
	only := c.fs.Int64("approval", 0, "decide only this approval id (default: every pending gate of the run)")
	client, pos, of, jsonOut, code, ok := c.parseRun(args, lookupEnv)
	if !ok {
		return code
	}
	ctx := context.Background()
	run, err := client.GetPipelineRun(ctx, pos[0], pos[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get run %q: %w", pos[1], err))
	}
	decision := "approved"
	if *reject {
		decision = "rejected"
	}
	if run.Hold != nil && run.Hold.State == "pending" && *only == 0 {
		if err := client.DecidePipelineRunHold(ctx, pos[0], pos[1], decision); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("decide hold on run %q: %w", pos[1], err))
		}
		return c.write(of, map[string]string{"decision": decision, "hold": run.Hold.Reason}, func() {
			_, _ = fmt.Fprintf(stdout, "%s run %s held for approval (%s)\n", decision, pos[1], run.Hold.Reason)
		})
	}
	var decided []int64
	for _, a := range run.Approvals {
		if a.Decision != "" || (*only != 0 && a.ID != *only) {
			continue
		}
		if err := client.DecidePipelineApproval(ctx, pos[0], pos[1], a.ID, decision, *comment); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("decide approval %d: %w", a.ID, err))
		}
		decided = append(decided, a.ID)
	}
	if len(decided) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("run %s has no pending approval gates", pos[1]))
	}
	return c.write(of, map[string]any{"decision": decision, "approvals": decided}, func() {
		_, _ = fmt.Fprintf(stdout, "%s %d approval gate(s) on run %s\n", decision, len(decided), pos[1])
	})
}

var valueFlags = map[string]bool{"replay": true, "token": true, "api-url": true, "profile": true, "output": true, "query": true}

// countPositionals counts the non-flag arguments, skipping the value of a
// flag that takes one (--replay, --token, and the other value flags).
func countPositionals(args []string) int {
	n := 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch name := strings.TrimLeft(a, "-"); {
		case strings.HasPrefix(a, "-") && !strings.Contains(a, "=") && valueFlags[name]:
			i++
		case strings.HasPrefix(a, "-"):
		default:
			n++
		}
	}
	return n
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
