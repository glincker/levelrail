package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const jobsImageUsage = `Usage:
  %[1]s jobs run --image IMAGE --project P [flags] [-- <command> [args...]]
  %[1]s jobs image list --project P
  %[1]s jobs image get <job-id> --project P
  %[1]s jobs image cancel <job-id> --project P

Run an image once in a project, without an app. The output is printed while the
job runs, the exit code is the command's own, and the container is removed
afterwards. The history stays with the project. Needs write on the project.

The command is an exact argv that replaces the entrypoint and command of the
image. Leave it out to run the image as it is. The job gets no volumes, no
host paths and no published ports.

Flags for run:
  --image IMAGE              image to run, always pulled from its registry
  --project P                project id or name
  --command STR              command to run, instead of the words after --
                             (quotes group words; no shell involved)
  --environment E            environment id or name (default: the project default);
                             one that needs approval is refused
  --env K=V                  variable for the job (repeatable)
  --secret K=env:VAR         secret from a local variable or a file (K=file:PATH),
                             hidden in the output (repeatable)
  --memory MB                memory limit in MB
  --cpu CORES                CPU limit, e.g. 0.5
  --timeout DURATION         longest run time, e.g. 10m
  --registry-credential NAME saved credential for a private image
  --detach                   return at once instead of waiting
  --poll DURATION            status poll interval while waiting (default 2s)

A timeout exits 124, a job that ended without an exit code exits 5. Ctrl-C or
SIGTERM cancels the job on the server and exits 130.
`

// maxImageJobPollFailures in a row are tolerated, since the server keeps running the job.
const maxImageJobPollFailures = 3

// wantsImageJob reports whether a "jobs run" call names an image instead of an app.
func wantsImageJob(args []string) bool {
	// ref: a3f60ac103bc
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--image" || a == "-image" || strings.HasPrefix(a, "--image=") || strings.HasPrefix(a, "-image=") {
			return true
		}
	}
	return false
}

func imageJobActive(j apiclient.ImageJob) bool {
	return j.Status == "starting" || j.Status == "running"
}

type imageJobFlags struct {
	req                  apiclient.ImageJobRequest
	project, environment string
	command              string
	env, secrets         stringMapFlag
	cpu                  float64
	timeout, poll        time.Duration
	detach               bool
}

func (f *imageJobFlags) register(fs *flag.FlagSet) {
	f.env, f.secrets = stringMapFlag{}, stringMapFlag{}
	fs.StringVar(&f.req.Image, "image", "", "image to run")
	fs.StringVar(&f.project, "project", "", "project id or name")
	fs.StringVar(&f.environment, "environment", "", "environment id or name")
	fs.StringVar(&f.command, "command", "", "command to run")
	fs.Var(f.env, "env", "K=V, variable for the job (repeatable)")
	fs.Var(f.secrets, "secret", "K=env:VAR or K=file:PATH, secret for the job (repeatable)")
	fs.IntVar(&f.req.MemoryLimitMB, "memory", 0, "memory limit in MB")
	fs.Float64Var(&f.cpu, "cpu", 0, "CPU limit in cores")
	fs.DurationVar(&f.timeout, "timeout", 0, "longest run time")
	fs.StringVar(&f.req.RegistryCredential, "registry-credential", "", "saved credential for a private image")
	fs.BoolVar(&f.detach, "detach", false, "return at once instead of waiting")
	fs.DurationVar(&f.poll, "poll", 2*time.Second, "status poll interval while waiting")
}

func (f *imageJobFlags) build(args, words []string, lookupEnv func(string) (string, bool)) error {
	if f.req.Image == "" || f.project == "" {
		return newValidationError("--image and --project are required")
	}
	if f.poll <= 0 || f.timeout < 0 || f.cpu < 0 || f.req.MemoryLimitMB < 0 {
		return newValidationError("--poll must be positive; --timeout, --cpu and --memory must not be negative")
	}
	if len(words) > 0 && !slices.Contains(args, "--") {
		return newValidationError("put the command after --; an image job takes no app name")
	}
	if f.command != "" {
		if len(words) > 0 {
			return newValidationError("give the command with --command or after --, not both")
		}
		parsed, err := splitCommand(f.command)
		if err != nil {
			return err
		}
		words = parsed
	}
	secrets, err := resolveSecretFlags(f.secrets, lookupEnv)
	if err != nil {
		return newValidationError("%s", err.Error())
	}
	f.req.Command, f.req.Env, f.req.Secrets = words, f.env, secrets
	f.req.CPULimitMillis, f.req.TimeoutSeconds = int(f.cpu*1000), int(f.timeout.Seconds())
	return nil
}

func runJobsRunImage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "jobs run", "print the finished job as JSON to stdout and nothing else", stderr)
	var f imageJobFlags
	f.register(fs)
	fs.Usage = func() { _, _ = fmt.Fprintf(stderr, jobsImageUsage, prog) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	if err := f.build(args, fs.Args(), lookupEnv); err != nil {
		return fail(err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	project := resolveProjectID(client, f.project)
	ctx := context.Background()
	if f.environment != "" {
		id, err := resolveImageJobEnvironment(ctx, client, project, f.environment)
		if err != nil {
			return fail(err)
		}
		f.req.EnvironmentID = id
	}
	// Registered before the create call so an early Ctrl-C still reaches the job.
	sigCtx, stop := ctx, func() {}
	if !f.detach {
		sigCtx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	}
	defer stop()
	job, err := client.StartImageJob(ctx, project, f.req)
	if err != nil {
		return fail(fmt.Errorf("run image %q: %w", f.req.Image, err))
	}
	if f.detach {
		return writeResult(stdout, stderr, of, job, func() {
			_, _ = fmt.Fprintf(stdout, "started job %s; follow it with: %s jobs image get %s --project %s\n", job.ID, prog, job.ID, f.project)
		})
	}

	textOut := of.Format != outputJSON && of.Query == ""
	var shown int64
	fails := 0
	for imageJobActive(job) {
		select {
		case <-sigCtx.Done():
			// A second signal kills the CLI if the cancel itself hangs.
			stop()
			return interruptImageJob(prog, client, project, job.ID, stderr)
		case <-time.After(f.poll):
		}
		next, err := client.GetImageJob(sigCtx, project, job.ID)
		if err != nil {
			if sigCtx.Err() != nil {
				continue
			}
			var apiErr *apiclient.APIError
			if fails++; fails > maxImageJobPollFailures || (errors.As(err, &apiErr) && apiErr.StatusCode == 404) {
				return fail(fmt.Errorf("get job %q (it may still be running on the server): %w", job.ID, err))
			}
			continue
		}
		fails, job = 0, next
		if textOut {
			shown = writeImageJobOutput(stdout, stderr, job, shown)
		}
	}
	code = imageJobExitCode(job)
	if !textOut {
		if rc := writeResult(stdout, stderr, of, job, func() {}); rc != exitOK {
			return rc
		}
		return code
	}
	if job.OutputWithheld {
		_, _ = fmt.Fprintln(stderr, "output withheld: this token lacks the read_sensitive ability, so only the status and exit code are shown")
	}
	if job.Status != "succeeded" {
		_, _ = fmt.Fprintf(stderr, "%s: job %s %s: %s\n", prog, job.ID, imageJobStatusText(job.Status), job.Reason)
	}
	return code
}

// writeImageJobOutput prints what is new since shown bytes of output, and says when some was dropped.
func writeImageJobOutput(stdout, stderr io.Writer, job apiclient.ImageJob, shown int64) int64 {
	end := job.OutputStart + int64(len(job.Output))
	if end <= shown {
		return shown
	}
	from := max(shown-job.OutputStart, 0)
	if job.OutputStart > shown {
		_, _ = fmt.Fprintf(stderr, "[%d bytes of output are not shown, the server keeps only the end]\n", job.OutputStart-shown)
	}
	_, _ = io.WriteString(stdout, safeLogText(job.Output[from:]))
	return end
}

func imageJobStatusText(status string) string { return strings.ReplaceAll(status, "_", " ") }

func imageJobExitCode(j apiclient.ImageJob) int {
	switch {
	case j.Status == "succeeded":
		return exitOK
	case j.Status == "timed_out":
		return exitRunTimeout
	case j.ExitCode != nil && *j.ExitCode > 0 && *j.ExitCode < 256:
		return *j.ExitCode
	}
	return exitDeployFailed
}

func interruptImageJob(prog string, client *Client, project, id string, stderr io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), oneShotCancelTimeout)
	defer cancel()
	if _, err := client.CancelImageJob(ctx, project, id); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: cancel job %s: %v\nit may still be running. Cancel it with: %s jobs image cancel %s --project %s\n", prog, id, err, prog, id, project)
		return exitInterrupted
	}
	_, _ = fmt.Fprintf(stderr, "%s: cancelled job %s; its container is removed\n", prog, id)
	return exitInterrupted
}

// resolveImageJobEnvironment accepts an id or a name. An id that is not listed goes to the server as it is.
func resolveImageJobEnvironment(ctx context.Context, client *Client, project, ref string) (string, error) {
	envs, err := client.ListEnvironments(ctx, project)
	if err != nil {
		return "", fmt.Errorf("list environments of %q: %w", project, err)
	}
	for _, e := range envs {
		if e.ID == ref {
			return ref, nil
		}
	}
	for _, e := range envs {
		if e.Name == ref {
			return e.ID, nil
		}
	}
	return ref, nil
}

// runJobsImage serves the history commands of image jobs.
func runJobsImage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintf(stderr, jobsImageUsage, prog)
		return exitUsage
	}
	verb := args[0]
	if verb == "-h" || verb == "--help" || verb == "help" {
		_, _ = fmt.Fprintf(stdout, jobsImageUsage, prog)
		return exitOK
	}
	want := 1
	switch verb {
	case "list":
		want = 0
	case "get", "cancel":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown jobs image subcommand %q\n\n", prog, verb)
		_, _ = fmt.Fprintf(stderr, jobsImageUsage, prog)
		return exitUsage
	}
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "jobs image "+verb, "print the result as JSON to stdout and nothing else", stderr)
	project := fs.String("project", "", "project id or name")
	fs.Usage = func() { _, _ = fmt.Fprintf(stderr, jobsImageUsage, prog) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, code, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	if fs.NArg() != want || *project == "" {
		_, _ = fmt.Fprintf(stderr, "%s: jobs image %s needs --project and %d job id(s)\n\n", prog, verb, want)
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	projectID, ctx := resolveProjectID(client, *project), context.Background()
	if verb == "list" {
		jobs, err := client.ListImageJobs(ctx, projectID)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list image jobs of %q: %w", *project, err))
		}
		return writeResult(stdout, stderr, of, jobs, func() { printImageJobs(stdout, jobs) })
	}
	id, call := fs.Arg(0), client.GetImageJob
	if verb == "cancel" {
		call = client.CancelImageJob
	}
	job, err := call(ctx, projectID, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s image job %q: %w", verb, id, err))
	}
	return writeResult(stdout, stderr, of, job, func() {
		if verb == "cancel" {
			_, _ = fmt.Fprintf(stdout, "cancel requested for job %s\n", job.ID)
			return
		}
		printImageJobs(stdout, []apiclient.ImageJob{job})
		if job.Reason != "" {
			_, _ = fmt.Fprintln(stdout, job.Reason)
		}
		if job.OutputWithheld {
			_, _ = fmt.Fprintln(stderr, "output withheld: this token lacks the read_sensitive ability")
		}
		if job.Output != "" {
			_, _ = fmt.Fprintln(stdout)
			writeImageJobOutput(stdout, stderr, job, 0)
		}
	})
}

func printImageJobs(out io.Writer, jobs []apiclient.ImageJob) {
	if len(jobs) == 0 {
		_, _ = fmt.Fprintln(out, "no image jobs yet")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tSTATUS\tEXIT\tIMAGE\tCOMMAND\tCREATED")
	for _, j := range jobs {
		exit := "-"
		if j.ExitCode != nil {
			exit = fmt.Sprint(*j.ExitCode)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", j.ID, imageJobStatusText(j.Status), exit, j.Image, imageJobCommandCell(j.Command, j.CommandWithheld), j.CreatedAt)
	}
	_ = tw.Flush()
}

func imageJobCommandCell(command string, withheld bool) string {
	if withheld {
		return "(hidden: needs read_sensitive)"
	}
	return flattenCell(command)
}
