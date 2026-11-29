package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runPipelinesRetry(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines retry", "print the result as JSON", stdout, stderr)
	failed := c.fs.Bool("failed", false, "re-run every job that did not succeed, and what depends on them (the default)")
	job := c.fs.String("job", "", "re-run only this job and what depends on it")
	follow := c.fs.Bool("follow", false, "stream the run until it finishes again")
	client, pos, of, jsonOut, code, ok := c.parse(args, 2, 2, lookupEnv)
	if !ok {
		return code
	}
	if *failed && *job != "" {
		_, _ = fmt.Fprintf(stderr, "%s: pipelines retry takes --failed or --job, not both\n", prog)
		return exitUsage
	}
	ctx := context.Background()
	var res apiclient.PipelineJobsResult
	var err error
	if *job != "" {
		res, err = client.RetryPipelineJob(ctx, pos[0], pos[1], *job)
	} else {
		res, err = client.RerunFailedPipelineRun(ctx, pos[0], pos[1])
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("retry run %q: %w", pos[1], err))
	}
	if code := c.write(of, res, func() {
		_, _ = fmt.Fprintf(stdout, "run %s retrying: %s\n", pos[1], strings.Join(res.Jobs, ", "))
	}); code != exitOK || !*follow {
		return code
	}
	return followPipelineRun(prog, client, pos[0], pos[1], "", stdout, stderr, jsonOut)
}

func runPipelinesCancel(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines cancel", "print the result as JSON", stdout, stderr)
	job := c.fs.String("job", "", "cancel only this job and what depends on it")
	client, pos, of, jsonOut, code, ok := c.parse(args, 2, 2, lookupEnv)
	if !ok {
		return code
	}
	if *job != "" {
		if err := client.CancelPipelineJob(context.Background(), pos[0], pos[1], *job); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("cancel job %q of run %q: %w", *job, pos[1], err))
		}
		return c.write(of, map[string]string{"status": "cancelling", "job": *job}, func() {
			_, _ = fmt.Fprintf(stdout, "job %s of run %s is being cancelled\n", *job, pos[1])
		})
	}
	if err := client.CancelPipelineRun(context.Background(), pos[0], pos[1]); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("cancel run %q: %w", pos[1], err))
	}
	return c.write(of, map[string]string{"status": "cancelling"}, func() { _, _ = fmt.Fprintf(stdout, "run %s is being cancelled\n", pos[1]) })
}
