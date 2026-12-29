package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/pipeline"
)

// scopedVerbs maps a verb to its argument count range.
var scopedVerbs = map[string][2]int{
	"list": {0, 0}, "get": {1, 1}, "save": {1, 1}, "delete": {1, 1}, "run": {1, 1}, "runs": {0, 1},
	"run-get": {1, 1}, "logs": {1, 1}, "cancel": {1, 1}, "rerun": {1, 1}, "approve": {2, 2},
	"retry": {1, 1}, "release": {1, 1}, "artifacts": {1, 1},
}

// runPipelinesScoped handles `pipelines scoped <verb> --instance|--project <id>`.
func runPipelinesScoped(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4e33289aeade
	var sub string
	var rest []string
	if len(args) > 0 {
		sub, rest = args[0], args[1:]
	}
	n, known := scopedVerbs[sub]
	if !known {
		_, _ = fmt.Fprintf(stderr, "%s: pipelines scoped needs list, get, save, delete, run, runs, run-get, logs, cancel, rerun, approve, retry, release or artifacts\n\n%s", prog, pipelinesUsage(prog))
		return exitUsage
	}
	c := newPipelineCmd(prog, "pipelines scoped "+sub, "print the result as JSON", stdout, stderr)
	instance := c.fs.Bool("instance", false, "instance level pipelines (needs an instance admin)")
	project := c.fs.String("project", "", "pipelines of this project id")
	name := c.fs.String("name", "", "save: pipeline name (default: the file's name field)")
	ref := c.fs.String("ref", "", "run: git ref recorded on the run")
	reject := c.fs.Bool("reject", false, "approve, release: reject instead of approving")
	comment := c.fs.String("comment", "", "approve: note recorded with the decision")
	limit := c.fs.Int("limit", 20, "runs: how many runs to show")
	job := c.fs.String("job", "", "retry, cancel: only this job and what depends on it; logs: only this job")
	download := c.fs.String("download", "", "artifacts: job key whose artifact archive to download")
	out := c.fs.String("out", "", "artifacts: file to write the download to")
	follow := c.fs.Bool("follow", false, "logs: stream until the run finishes")
	c.fs.BoolVar(follow, "f", false, "logs: shorthand for --follow")
	var inputs csvListFlag
	c.fs.Var(&inputs, "input", "run: name=value parameters (comma separated)")
	client, pos, of, jsonOut, code, ok := c.parse(rest, n[0], n[1], lookupEnv)
	if !ok {
		return code
	}
	if *instance == (*project != "") {
		return usageError(stderr, prog, "pipelines scoped needs exactly one of --instance or --project")
	}
	s := apiclient.PipelineScope{Project: *project}
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("pipelines scoped %s: %w", sub, err))
	}
	done := func(msg string) int {
		return c.write(of, map[string]string{"status": msg}, func() { _, _ = fmt.Fprintln(stdout, msg) })
	}
	printRun := func(r apiclient.PipelineRunResource) int {
		return c.write(of, r, func() {
			_, _ = fmt.Fprintf(stdout, "%s\t#%d\t%s\t%s\t%s\n", r.ID, r.Number, r.PipelineName, r.Status, r.Reason)
			for _, j := range r.Jobs {
				_, _ = fmt.Fprintf(stdout, "  job %s\t%s\t%s\n", j.Key, j.Status, j.Reason)
			}
			for _, a := range r.Approvals {
				if a.Decision == "" {
					_, _ = fmt.Fprintf(stdout, "  approval %d\t%s\t%s\n", a.ID, a.Job, a.Message)
				}
			}
		})
	}
	switch sub {
	case "list":
		list, err := client.ListScopedPipelines(ctx, s)
		if err != nil {
			return fail(err)
		}
		return c.write(of, list, func() {
			if len(list) == 0 {
				_, _ = fmt.Fprintln(stdout, emptyNextStep("pipelines", scopedSaveHint(*project)))
			}
			for _, p := range list {
				_, _ = fmt.Fprintf(stdout, "%s\t%t\t%s\t%d jobs\n", p.Name, p.Enabled, strings.Join(p.Triggers, ","), p.Jobs)
			}
		})
	case "get":
		p, err := client.GetScopedPipeline(ctx, s, pos[0])
		if err != nil {
			return fail(err)
		}
		return c.write(of, p, func() { _, _ = fmt.Fprint(stdout, p.YAML) })
	case "save":
		p, err := saveScopedPipeline(ctx, client, s, pos[0], *name)
		if err != nil {
			return fail(err)
		}
		return c.write(of, p, func() { _, _ = fmt.Fprintf(stdout, "pipeline %q saved\n", p.Name) })
	case "delete":
		if err := client.DeleteScopedPipeline(ctx, s, pos[0]); err != nil {
			return fail(err)
		}
		return done("deleted")
	case "run":
		values := map[string]string{}
		for _, kv := range inputs {
			k, v, found := strings.Cut(kv, "=")
			if !found {
				return fail(newValidationError("--input %q must be name=value", kv))
			}
			values[k] = v
		}
		r, err := client.StartScopedPipelineRun(ctx, s, pos[0], apiclient.PipelineStartRequest{Ref: *ref, Inputs: values})
		if err != nil {
			return fail(err)
		}
		return printRun(r)
	case "runs":
		filter := ""
		if len(pos) > 0 {
			filter = pos[0]
		}
		runs, err := client.ListScopedPipelineRuns(ctx, s, filter, *limit)
		if err != nil {
			return fail(err)
		}
		return c.write(of, runs, func() {
			for _, r := range runs {
				_, _ = fmt.Fprintf(stdout, "%s\t#%d\t%s\t%s\n", r.ID, r.Number, r.PipelineName, r.Status)
			}
		})
	case "run-get":
		r, err := client.GetScopedPipelineRun(ctx, s, pos[0])
		if err != nil {
			return fail(err)
		}
		return printRun(r)
	case "logs":
		if *follow {
			return followPipelineRunWith(prog, client, s.RunRef(), pos[0], stdout, stderr, jsonOut, func(ctx context.Context, on func(apiclient.PipelineStreamEvent) error) error {
				return client.StreamScopedPipelineRunEvents(ctx, s, pos[0], *job, on)
			})
		}
		lines, err := client.ListScopedPipelineRunLogs(ctx, s, pos[0], 0)
		if err != nil {
			return fail(err)
		}
		return c.write(of, lines, func() {
			for _, l := range lines {
				_, _ = fmt.Fprintf(stdout, "[%s] %s\n", l.Job, l.Line)
			}
		})
	case "retry":
		var res apiclient.PipelineJobsResult
		var err error
		if *job != "" {
			res, err = client.RetryScopedPipelineJob(ctx, s, pos[0], *job)
		} else {
			res, err = client.RerunFailedScopedPipelineRun(ctx, s, pos[0])
		}
		if err != nil {
			return fail(err)
		}
		return c.write(of, res, func() {
			_, _ = fmt.Fprintf(stdout, "run %s retrying: %s\n", pos[0], strings.Join(res.Jobs, ", "))
		})
	case "release":
		decision := "approved"
		if *reject {
			decision = "rejected"
		}
		if err := client.DecideScopedPipelineRunHold(ctx, s, pos[0], decision); err != nil {
			return fail(err)
		}
		return done(decision)
	case "artifacts":
		list, err := client.ListScopedPipelineRunArtifacts(ctx, s, pos[0])
		if err != nil {
			return fail(err)
		}
		if *download == "" {
			return c.write(of, list, func() { printArtifacts(stdout, list) })
		}
		for _, a := range list {
			if a.Job == *download {
				return downloadArtifact(func(w io.Writer) (int64, string, error) {
					return client.DownloadScopedPipelineArtifact(ctx, s, pos[0], a.ID, w)
				}, pos[0], a, *out, of, c, stdout, stderr, jsonOut)
			}
		}
		return fail(fmt.Errorf("run %q has no artifact from job %q", pos[0], *download))
	case "cancel":
		if *job != "" {
			if err := client.CancelScopedPipelineJob(ctx, s, pos[0], *job); err != nil {
				return fail(err)
			}
			return done("cancelling")
		}
		if err := client.CancelScopedPipelineRun(ctx, s, pos[0]); err != nil {
			return fail(err)
		}
		return done("cancelling")
	case "rerun":
		r, err := client.RerunScopedPipelineRun(ctx, s, pos[0])
		if err != nil {
			return fail(err)
		}
		return printRun(r)
	default:
		id, err := strconv.ParseInt(pos[1], 10, 64)
		if err != nil {
			return fail(newValidationError("approval id %q is not a number", pos[1]))
		}
		decision := "approved"
		if *reject {
			decision = "rejected"
		}
		if err := client.DecideScopedPipelineApproval(ctx, s, pos[0], id, decision, *comment); err != nil {
			return fail(err)
		}
		return done(decision)
	}
}

// parseRun parses a run verb taking <app> <run-id>, or --instance or
// --project <id> with just <run-id>. pos[0] is then the scope's run ref.
func (c *pipelineCmd) parseRun(args []string, lookupEnv func(string) (string, bool)) (client *Client, pos []string, of outputFlags, jsonOut bool, code int, ok bool) {
	instance := c.fs.Bool("instance", false, "the run belongs to an instance pipeline (needs an instance admin)")
	project := c.fs.String("project", "", "the run belongs to a pipeline of this project id")
	client, pos, of, jsonOut, code, ok = c.parse(args, 1, 2, lookupEnv)
	if !ok {
		return client, pos, of, jsonOut, code, false
	}
	scoped := *instance || *project != ""
	want := 2
	if scoped {
		want = 1
	}
	if (*instance && *project != "") || len(pos) != want {
		_, _ = fmt.Fprintf(c.stderr, "%s: %s takes <app> <run-id>, or one of --instance or --project with <run-id>\n\n", c.prog, c.label)
		c.fs.Usage()
		return client, pos, of, jsonOut, exitUsage, false
	}
	if scoped {
		pos = []string{apiclient.PipelineScope{Project: *project}.RunRef(), pos[0]}
	}
	return client, pos, of, jsonOut, code, true
}

// runRefArgs spells an app or scope run ref back as command line arguments.
func runRefArgs(app string) string {
	if app == (apiclient.PipelineScope{}).RunRef() {
		return "--instance"
	}
	if id, ok := strings.CutPrefix(app, "@project:"); ok {
		return "--project " + id
	}
	return app
}

// saveScopedPipeline creates the file's pipeline, or replaces it when it exists.
func saveScopedPipeline(ctx context.Context, client *Client, s apiclient.PipelineScope, file, name string) (apiclient.PipelineResource, error) {
	var none apiclient.PipelineResource
	data, err := pipeline.ReadFile(file)
	if err != nil {
		return none, err
	}
	def, issues := pipeline.Validate(data)
	if len(issues) > 0 {
		return none, newValidationError("%s is not a valid pipeline: %s", file, issues[0])
	}
	name = firstNonEmptyString(name, def.Name, strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)))
	list, err := client.ListScopedPipelines(ctx, s)
	if err != nil {
		return none, err
	}
	req := apiclient.PipelineSaveRequest{Name: name, YAML: string(data)}
	for _, p := range list {
		if p.Name == name {
			return client.UpdateScopedPipeline(ctx, s, name, req)
		}
	}
	return client.CreateScopedPipeline(ctx, s, req)
}

// scopedSaveHint is the save command in the same scope that was listed.
func scopedSaveHint(project string) string {
	if project == "" {
		return "pipelines scoped save <file> --instance"
	}
	return "pipelines scoped save <file> --project " + shellWord(project)
}
