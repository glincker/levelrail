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
	"strconv"
	"strings"
	"syscall"

	"github.com/glincker/levelrail/internal/pipeline"
)

// repeatFlag collects a repeated string flag.
type repeatFlag []string

func (r *repeatFlag) String() string     { return strings.Join(*r, ",") }
func (r *repeatFlag) Set(v string) error { *r = append(*r, v); return nil }

type runLocalOptions struct {
	file, job, dir, envFile, ref, sha, app string
	secrets, exclude                       repeatFlag
	inputs                                 kvFlag
	envFiles, jsonOut                      bool
}

func runLocalUsage(w io.Writer, prog string, fs *flag.FlagSet) {
	// ref: b8d0400adc76
	_, _ = fmt.Fprintf(w, `Usage:
  %s pipelines run-local <file> [job] [--dir D] [--env-file F] [--secret NAME[=V]] [--param k=v]
      [--exclude G] [--include-env-files] [--ref R] [--sha S] [--app A] [--json]

Runs a pipeline file's jobs in local Docker containers, with the same needs,
stage, matrix, condition, service and finally rules as the server. Each job gets
a scratch copy of the working tree; your checkout is never changed. Nothing is
read from a control plane. Anything that cannot run locally fails the command
before a container starts.

Flags:
`, prog)
	fs.SetOutput(w)
	fs.PrintDefaults()
}

func runPipelinesRunLocal(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	o := runLocalOptions{inputs: kvFlag{}}
	fs := flag.NewFlagSet(prog+" pipelines run-local", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.dir, "dir", ".", "working tree copied into each job")
	fs.StringVar(&o.envFile, "env-file", "", "read secrets from this KEY=VALUE file (never copied into a job)")
	fs.Var(&o.secrets, "secret", "secret as NAME=VALUE, or NAME to read it from your shell (repeatable, overrides --env-file)")
	fs.Var(o.inputs, "param", "parameter as key=value (repeatable)")
	fs.Var(&o.exclude, "exclude", "glob of a path or file name to leave out of the copy (repeatable)")
	fs.BoolVar(&o.envFiles, "include-env-files", false, "copy .env files into jobs (left out by default)")
	fs.StringVar(&o.ref, "ref", "", "value of PIPELINE_REF, such as refs/heads/main")
	fs.StringVar(&o.sha, "sha", "", "value of PIPELINE_SHA")
	fs.StringVar(&o.app, "app", "local", "value of PIPELINE_APP")
	fs.BoolVar(&o.jsonOut, "json", false, "print the final report as JSON (job output goes to stderr)")
	fs.Usage = func() { runLocalUsage(stderr, prog, fs) }
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		_, _ = fmt.Fprintf(stderr, "%s: pipelines run-local takes a file and an optional job\n", prog)
		return exitUsage
	}
	o.file, o.job = fs.Arg(0), fs.Arg(1)

	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	return runLocal(prog, o, pipeline.ConnectLocalDocker, signals, stdout, stderr, lookupEnv)
}

// localSecretValues reads only the secrets the user handed over.
func localSecretValues(o runLocalOptions, lookupEnv func(string) (string, bool)) (map[string]string, error) {
	out := map[string]string{}
	if o.envFile != "" {
		data, err := os.ReadFile(o.envFile)
		if err != nil {
			return nil, fmt.Errorf("read --env-file: %w", err)
		}
		for _, e := range parseEnvFileBytes(data) {
			out[e.Key] = e.Value
		}
	}
	for _, s := range o.secrets {
		name, value, ok := strings.Cut(s, "=")
		if !ok {
			if value, ok = lookupEnv(name); !ok {
				return nil, fmt.Errorf("--secret %s: not set in your shell", name)
			}
		}
		out[name] = value
	}
	return out, nil
}

// preflightLocal fails on anything the run could not honor, before Docker is touched.
func preflightLocal(prog string, o runLocalOptions, plan *pipeline.LocalPlan, secrets map[string]string, stderr io.Writer) int {
	if len(plan.Unsupported) > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: %s uses features that cannot run locally:\n", prog, o.file)
		for _, i := range plan.Unsupported {
			_, _ = fmt.Fprintf(stderr, "  %s: %s\n", i.Path, i.Message)
		}
		_, _ = fmt.Fprintln(stderr, "nothing was run; name a job that does not need these, or run the pipeline on the server")
		return exitValidation
	}
	var bad []string
	for _, n := range plan.Secrets {
		if v, ok := secrets[n]; !ok {
			bad = append(bad, n+" (not provided)")
		} else if len(v) < pipeline.MinLocalSecretLen {
			bad = append(bad, n+" (too short to mask)")
		}
	}
	if len(bad) > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: secrets are read only from --env-file or --secret: %s\n", prog, strings.Join(bad, ", "))
		return exitValidation
	}
	return exitOK
}

func runLocal(prog string, o runLocalOptions, connect func() (pipeline.LocalDocker, error), signals <-chan os.Signal, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fail := func(err error) int { return reportError(stdout, stderr, o.jsonOut, err) }
	data, err := os.ReadFile(o.file)
	if err != nil {
		return fail(fmt.Errorf("read %s: %w", o.file, err))
	}
	plan, issues := pipeline.PlanLocal(data, o.job)
	if len(issues) > 0 {
		for _, i := range issues {
			_, _ = fmt.Fprintf(stderr, "%s:%s\n", o.file, i)
		}
		return exitValidation
	}
	inputs, err := pipeline.ResolveParameters(plan.Def, o.inputs, 0)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
		return exitValidation
	}
	secrets, err := localSecretValues(o, lookupEnv)
	if err != nil {
		return fail(err)
	}
	if code := preflightLocal(prog, o, plan, secrets, stderr); code != exitOK {
		return code
	}
	maxBytes := int64(pipeline.DefaultLocalMaxWorkspace)
	if v, ok := lookupEnv(pipeline.EnvLocalMaxWorkspace); ok {
		if maxBytes, err = strconv.ParseInt(v, 10, 64); err != nil || maxBytes <= 0 {
			return fail(fmt.Errorf("%s must be a positive number of bytes", pipeline.EnvLocalMaxWorkspace))
		}
	}
	tree := pipeline.LocalTree{Exclude: o.exclude, EnvFiles: o.envFiles}
	if tree.Root, err = filepath.Abs(o.dir); err == nil {
		tree.Root, err = filepath.EvalSymlinks(tree.Root)
	}
	if err != nil {
		return fail(fmt.Errorf("--dir: %w", err))
	}
	if o.envFile != "" {
		abs, err := filepath.Abs(o.envFile)
		if err == nil {
			abs, err = filepath.EvalSymlinks(abs)
		}
		if err != nil {
			return fail(fmt.Errorf("--env-file: %w", err))
		}
		tree.Skip = []string{abs}
	}
	client, err := connect()
	if err != nil {
		return fail(fmt.Errorf("connect to Docker: %w", err))
	}
	logs := stdout
	if o.jsonOut {
		logs = stderr
	}
	report, err := pipeline.RunLocal(context.Background(), client, pipeline.LocalOptions{
		Plan: plan, Inputs: inputs, Secrets: secrets, Tree: tree, MaxBytes: maxBytes,
		App: o.app, Ref: o.ref, SHA: o.sha, Logs: logs, Errs: stderr, Signals: signals,
	})
	if report == nil {
		return fail(err)
	}
	if o.jsonOut {
		_ = writeJSONValue(stdout, report)
	} else {
		printLocalReport(stdout, *report)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
		return exitCheckFailed
	}
	if report.Interrupted || report.Status != pipeline.LocalSucceeded {
		return exitDeployFailed
	}
	return exitOK
}

func printLocalReport(w io.Writer, r pipeline.LocalReport) {
	_, _ = fmt.Fprintf(w, "\nrun %s: %s\n", r.Status, r.Reason)
	for _, j := range r.Jobs {
		_, _ = fmt.Fprintf(w, "  %s: %s (%s)\n", j.Job, j.Status, j.Reason)
		for _, s := range j.Steps {
			line := "    " + s.Status + "  " + s.Name
			if s.Reason != "" {
				line += " (" + s.Reason + ")"
			}
			_, _ = fmt.Fprintln(w, line)
		}
	}
}
