package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	installJobPollInterval = time.Second
	installJobWaitDefault  = 25 * time.Minute // download limit, start checks and an undo
)

func installJobsUsage(prog string) string {
	// ref: 95d05e3fd308
	return fmt.Sprintf(`Usage:
  %[1]s plugins install-jobs start PLUGIN --source SRC [--version V] [--wait] [--timeout D] [flags]
                                                   install a signed marketplace plugin as a background job; --wait prints progress on stderr and the result on stdout
  %[1]s plugins install-jobs list [flags]          recent install jobs, newest first
  %[1]s plugins install-jobs get ID [flags]        one job with its steps
  %[1]s plugins orphans clean PLUGIN [flags]       remove leftover files and containers of a plugin that is not installed
`, prog)
}

func runPluginsInstallJobs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, installJobsUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, installJobsUsage(prog))
		return exitOK
	case "start":
		return runInstallJobStart(prog, rest, stdout, stderr, lookupEnv)
	case "list":
		return runInstallJobList(prog, rest, stdout, stderr, lookupEnv)
	case "get":
		return runInstallJobGet(prog, rest, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown plugins install-jobs subcommand %q\n\n%s", prog, args[0], installJobsUsage(prog))
		return exitUsage
	}
}

func runInstallJobStart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var source, version *string
	var wait *bool
	var timeout *time.Duration
	r, code, ok := newMarketplaceRun(prog, "install-jobs start", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		source = fs.String("source", "", "marketplace source id")
		version = fs.String("version", "", "listing version to require")
		wait = fs.Bool("wait", false, "wait for the job to end, progress on stderr")
		timeout = fs.Duration("timeout", installJobWaitDefault, "longest to wait with --wait")
	})
	if !ok {
		return code
	}
	id, ok := requireOneArg(r.fs, stderr, prog, "plugins install-jobs start", "plugin id")
	if !ok {
		return exitUsage
	}
	if *source == "" {
		_, _ = fmt.Fprintf(stderr, "%s: --source is required\n", prog)
		return exitUsage
	}
	ctx := context.Background()
	st, err := r.client.StartPluginInstallJob(ctx, apiclient.InstallJobInput{Source: *source, PluginID: id, Version: *version})
	if err != nil {
		return r.fail(stdout, stderr, "start plugin install", err)
	}
	if !*wait {
		return writeScheduledTaskResult(stdout, stderr, r.of, st, func() {
			_, _ = fmt.Fprintf(stdout, "Install job %s %s. Follow it with:\n  %s plugins install-jobs get %s\n", st.ID, st.State, prog, st.ID)
		})
	}
	job, err := waitInstallJob(ctx, r.client, st.ID, *timeout, stderr)
	if err != nil {
		return r.fail(stdout, stderr, "wait for plugin install", err)
	}
	rc := writeScheduledTaskResult(stdout, stderr, r.of, job, func() { printInstallJob(stdout, job) })
	if rc == exitOK && job.State != "ready" {
		return exitAPIError
	}
	return rc
}

func waitInstallJob(ctx context.Context, c *apiclient.Client, id string, timeout time.Duration, stderr io.Writer) (apiclient.InstallJob, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	last := ""
	for {
		job, err := c.GetPluginInstallJob(ctx, id)
		if err != nil {
			return apiclient.InstallJob{}, err
		}
		if job.State != last {
			last = job.State
			_, _ = fmt.Fprintf(stderr, "install %s: %s\n", job.PluginID, job.State)
		}
		if job.Finished() {
			return job, nil
		}
		select {
		case <-ctx.Done():
			return apiclient.InstallJob{}, ctx.Err()
		case <-time.After(installJobPollInterval):
		}
	}
}

func printInstallJob(w io.Writer, j apiclient.InstallJob) {
	_, _ = fmt.Fprintf(w, "%s  %s %s  %s\n", j.ID, j.PluginID, j.Version, j.State)
	for _, s := range j.Steps {
		line := fmt.Sprintf("  %-12s %s", s.Name, s.State)
		if s.Error != "" {
			line += "  " + s.Error
		}
		_, _ = fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
	if j.Error != "" {
		_, _ = fmt.Fprintf(w, "error: %s\n", j.Error)
	}
}

func runInstallJobList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	r, code, ok := newMarketplaceRun(prog, "install-jobs list", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	jobs, err := r.client.ListPluginInstallJobs(context.Background())
	if err != nil {
		return r.fail(stdout, stderr, "list plugin install jobs", err)
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, jobs, func() {
		for _, j := range jobs {
			_, _ = fmt.Fprintf(stdout, "%s  %-24s %-10s %s\n", j.ID, j.PluginID, j.State, j.CreatedAt)
		}
	})
}

func runInstallJobGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	r, code, ok := newMarketplaceRun(prog, "install-jobs get", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	id, ok := requireOneArg(r.fs, stderr, prog, "plugins install-jobs get", "job id")
	if !ok {
		return exitUsage
	}
	job, err := r.client.GetPluginInstallJob(context.Background(), id)
	if err != nil {
		return r.fail(stdout, stderr, "get plugin install job", err)
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, job, func() { printInstallJob(stdout, job) })
}

func runPluginsOrphans(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, installJobsUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, installJobsUsage(prog))
		return exitOK
	case "clean":
		return runOrphansClean(prog, rest, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown plugins orphans subcommand %q\n\n%s", prog, args[0], installJobsUsage(prog))
		return exitUsage
	}
}

func runOrphansClean(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	r, code, ok := newMarketplaceRun(prog, "orphans clean", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	id, ok := requireOneArg(r.fs, stderr, prog, "plugins orphans clean", "plugin id")
	if !ok {
		return exitUsage
	}
	removed, err := r.client.CleanPluginOrphans(context.Background(), id)
	if err != nil {
		return r.fail(stdout, stderr, "clean plugin orphans", err)
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, map[string][]string{"removed": removed}, func() {
		if len(removed) == 0 {
			_, _ = fmt.Fprintf(stdout, "nothing left over for %s\n", id)
			return
		}
		_, _ = fmt.Fprintf(stdout, "removed %s for %s\n", strings.Join(removed, ", "), id)
	})
}
