package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/pipeline"
)

// savePipelinesToProject stores each file as a project level pipeline; pos is
// the project id followed by a file or a repo pipeline directory.
func savePipelinesToProject(c *pipelineCmd, client *Client, pos []string, nameOverride string, jsonOut bool, of outputFlags) int {
	// ref: 417cf818822e
	ctx := context.Background()
	files := []string{pos[1]}
	if info, err := os.Stat(pos[1]); err == nil && info.IsDir() { //nolint:gosec // operator-supplied local path on their own CLI
		brandName, _ := client.BrandShortName(ctx)
		found, derr := pipeline.Discover(pos[1], brandName)
		if derr != nil || len(found) == 0 {
			return reportError(c.stdout, c.stderr, jsonOut, newValidationError("no pipeline files found under %s", pos[1]))
		}
		files, nameOverride = found, ""
	}
	var saved []apiclient.ProjectPipelineResource
	for _, f := range files {
		data, err := os.ReadFile(f) //nolint:gosec // operator-supplied CLI argument
		if err != nil {
			return reportError(c.stdout, c.stderr, jsonOut, fmt.Errorf("read %s: %w", f, err))
		}
		def, issues := pipeline.Validate(data)
		if len(issues) > 0 {
			for _, i := range issues {
				_, _ = fmt.Fprintf(c.stderr, "%s:%s\n", f, i)
			}
			return reportError(c.stdout, c.stderr, jsonOut, newValidationError("%s is not a valid pipeline", f))
		}
		stem := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		p, err := client.SaveProjectPipeline(ctx, pos[0], firstNonEmptyString(nameOverride, def.Name, stem), string(data))
		if err != nil {
			return reportError(c.stdout, c.stderr, jsonOut, fmt.Errorf("save project pipeline: %w", err))
		}
		saved = append(saved, p)
	}
	return c.write(of, saved, func() {
		for _, p := range saved {
			_, _ = fmt.Fprintf(c.stdout, "pipeline %q saved for project %q\n", p.Name, pos[0])
		}
	})
}

// runPipelinesProject handles `pipelines project list|apply|delete|retention`.
func runPipelinesProject(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintf(stderr, "%s: pipelines project needs list, apply, delete or retention\n\n%s", prog, pipelinesUsage(prog))
		return exitUsage
	}
	c := newPipelineCmd(prog, "pipelines project "+args[0], "print the result as JSON", stdout, stderr)
	switch args[0] {
	case "list":
		client, pos, of, jsonOut, code, ok := c.parse(args[1:], 1, 1, lookupEnv)
		if !ok {
			return code
		}
		rows, err := client.ListProjectPipelines(context.Background(), pos[0])
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		return c.write(of, rows, func() {
			for _, p := range rows {
				state := "valid"
				if !p.Valid {
					state = "invalid"
				}
				_, _ = fmt.Fprintf(stdout, "%s\t%d jobs\t%s\n", p.Name, p.Jobs, state)
			}
		})
	case "apply":
		client, pos, of, jsonOut, code, ok := c.parse(args[1:], 3, 3, lookupEnv)
		if !ok {
			return code
		}
		p, err := client.ApplyProjectPipeline(context.Background(), pos[0], pos[1], pos[2])
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		return c.write(of, p, func() {
			_, _ = fmt.Fprintf(stdout, "pipeline %q applied to app %q; runs execute for that app\n", p.Name, pos[2])
		})
	case "retention":
		return runPipelinesRetention(c, args[1:], lookupEnv)
	case "delete":
		client, pos, of, jsonOut, code, ok := c.parse(args[1:], 2, 2, lookupEnv)
		if !ok {
			return code
		}
		if err := client.DeleteProjectPipeline(context.Background(), pos[0], pos[1]); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		return c.write(of, map[string]string{"deleted": pos[1]}, func() { _, _ = fmt.Fprintf(stdout, "pipeline %q deleted from project %q\n", pos[1], pos[0]) })
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown pipelines project subcommand %q\n", prog, args[0])
	return exitUsage
}

// runStatusLines returns one line per job or step whose status differs from
// seen, then records the new status so a poll only prints changes.
func runStatusLines(seen map[string]string, run apiclient.PipelineRunResource) []string {
	var out []string
	note := func(key, line, status string) {
		if seen[key] != status {
			seen[key] = status
			out = append(out, line)
		}
	}
	note("run", fmt.Sprintf("run #%d %s", run.Number, run.Status), run.Status)
	for _, j := range run.Jobs {
		note("job:"+j.Key, fmt.Sprintf("  job %s: %s", j.Key, j.Status), j.Status)
		for _, s := range j.Steps {
			note(fmt.Sprintf("step:%s:%d", j.Key, s.Index), fmt.Sprintf("    step %s: %s", s.Name, s.Status), s.Status)
		}
	}
	return out
}

func pipelineRunDone(status string) bool {
	switch status {
	case "succeeded", "failed", "cancelled", "skipped":
		return true
	}
	return false
}

// watchPipelineRun prints status changes by polling the run, so it needs no
// stream and works through any proxy.
func watchPipelineRun(_ string, client *Client, app, runID string, stdout, stderr io.Writer, jsonOut bool) int {
	seen := map[string]string{}
	for {
		run, err := client.GetPipelineRun(context.Background(), app, runID)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read run: %w", err))
		}
		if !jsonOut {
			for _, l := range runStatusLines(seen, run) {
				_, _ = fmt.Fprintln(stdout, l)
			}
		}
		if pipelineRunDone(run.Status) {
			if jsonOut {
				_ = writeJSONValue(stdout, run)
			} else if run.Reason != "" {
				_, _ = fmt.Fprintf(stdout, "reason: %s\n", run.Reason)
			}
			if run.Status == "failed" || run.Status == "cancelled" {
				return exitNetwork
			}
			return exitOK
		}
		time.Sleep(max(watchInterval, 100*time.Millisecond))
	}
}
