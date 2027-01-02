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

// runAppsSmoke dispatches "apps smoke get|set|off|run|result <name>".
func runAppsSmoke(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsSmokeUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsSmokeUsage(prog))
		return exitOK
	case "get", "set", "off", "run", "result":
		return runAppsSmokeVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps smoke subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsSmokeUsage(prog))
		return exitUsage
	}
}

type smokeFlags struct {
	checks                       repeatedFlag
	onFailure, attempts, timeout string
	deploy, contains             string
	fromHealth, wait             bool
}

// smokePollInterval is how often "result --wait" asks again.
var smokePollInterval = 2 * time.Second

func runAppsSmokeVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps smoke " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var sf smokeFlags
	switch verb {
	case "set":
		fs.Var(&sf.checks, "check", "PATH or PATH=STATUS, repeatable; replaces the list")
		fs.StringVar(&sf.contains, "contains", "", "text every checked body must hold; \"\" removes it")
		fs.StringVar(&sf.onFailure, "on-failure", "", "notify or rollback")
		fs.StringVar(&sf.attempts, "attempts", "", "failed rounds in a row before a check counts, or default")
		fs.StringVar(&sf.timeout, "timeout", "", "how long one path may take, e.g. 5s, or default")
		fs.BoolVar(&sf.fromHealth, "from-health", false, "check the path of the app's http readiness probe; replaces the list")
	case "result":
		fs.StringVar(&sf.deploy, "deploy", "latest", "deploy id")
		fs.BoolVar(&sf.wait, "wait", false, "wait until the deploy has a result")
		fs.StringVar(&sf.timeout, "timeout", "5m", "with --wait: how long to wait")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsSmokeUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for app %q: %w", label, name, err))
	}

	switch verb {
	case "run":
		res, err := client.RunSmokeChecks(ctx, name)
		if err != nil {
			return fail(err)
		}
		if code := writeResult(stdout, stderr, of, res, func() { printSmokeRun(stdout, res.Run) }); code != exitOK {
			return code
		}
		// Skipped is not a pass: a script must not read "could not ask" as healthy.
		if res.Run.Status != "passed" {
			return exitDeployNotHealthy
		}
		return exitOK
	case "result":
		var window time.Duration
		if sf.wait {
			d, err := time.ParseDuration(sf.timeout)
			if err != nil || d <= 0 {
				return reportError(stdout, stderr, jsonOut, newValidationError("--timeout must be a valid positive duration, got %q", sf.timeout))
			}
			window = d
		}
		res, err := waitDeploySmoke(ctx, client, name, sf.deploy, window)
		if err != nil {
			return fail(fmt.Errorf("smoke result could not be read: %w", err))
		}
		if code := writeResult(stdout, stderr, of, res, func() { printDeploySmoke(stdout, res) }); code != exitOK {
			return code
		}
		switch {
		case res.State == "passed":
			return exitOK
		case sf.wait && res.State == "pending":
			return exitDeployTimeout
		case sf.wait, res.State == "failed", res.State == "skipped":
			return exitDeployNotHealthy
		}
		return exitOK
	}

	res, err := client.GetSmokeChecks(ctx, name)
	if err == nil && verb != "get" {
		req := res.SmokeChecksRequest
		req.Enabled = verb == "set"
		if err = sf.apply(fs, &req); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if sf.fromHealth {
			if len(sf.checks) > 0 {
				return reportError(stdout, stderr, jsonOut, newValidationError("use --from-health or --check, not both"))
			}
			health, herr := client.GetAppHealth(ctx, name)
			if herr != nil {
				return fail(herr)
			}
			check, cerr := smokeCheckFromHealth(health.Health)
			if cerr != nil {
				return reportError(stdout, stderr, jsonOut, cerr)
			}
			req.Checks = []apiclient.SmokeCheck{check}
		}
		if flagWasSet(fs, "contains") {
			if len(req.Checks) == 0 {
				return reportError(stdout, stderr, jsonOut, newValidationError("--contains needs a path, add one with --check"))
			}
			for i := range req.Checks {
				req.Checks[i].Contains = sf.contains
			}
		}
		res, err = client.SetSmokeChecks(ctx, name, req)
	}
	if err != nil {
		return fail(err)
	}
	return writeResult(stdout, stderr, of, res, func() { printSmokeChecks(stdout, res) })
}

// waitDeploySmoke reads a deploy's smoke result, asking again while it is
// pending and window is not over.
func waitDeploySmoke(ctx context.Context, client *Client, app, deploy string, window time.Duration) (apiclient.DeploySmokeResource, error) {
	deadline := time.Now().Add(window)
	guard := newPollGuard()
	for {
		res, err := client.GetDeploySmoke(ctx, app, deploy)
		switch {
		case err != nil:
			if !time.Now().Before(deadline) || guard.failed(err) != nil {
				return res, err
			}
		case res.State != "pending" || !time.Now().Before(deadline):
			return res, nil
		default:
			guard.ok()
			// Stay on the same deploy even if a newer one starts.
			deploy = res.DeployID
		}
		time.Sleep(min(smokePollInterval, time.Until(deadline)))
	}
}

func smokeCheckFromHealth(h *apiclient.ServiceHealth) (apiclient.SmokeCheck, error) {
	switch {
	case h == nil || h.Readiness == nil:
		return apiclient.SmokeCheck{}, newValidationError("the app has no readiness probe, name the path with --check")
	case len(h.Readiness.Exec) > 0 || h.Readiness.TCP || h.Readiness.Path == "":
		return apiclient.SmokeCheck{}, newValidationError("the app's readiness probe is not an http path, name one with --check")
	}
	return apiclient.SmokeCheck{Path: h.Readiness.Path, Status: h.Readiness.ExpectedStatus}, nil
}

// apply writes every flag the caller set onto req; "default" clears one.
func (f *smokeFlags) apply(fs *flag.FlagSet, req *apiclient.SmokeChecksRequest) error {
	var err error
	fs.Visit(func(fl *flag.Flag) {
		if err != nil {
			return
		}
		raw := fl.Value.String()
		switch fl.Name {
		case "check":
			req.Checks = make([]apiclient.SmokeCheck, 0, len(f.checks))
			for _, c := range f.checks {
				req.Checks = append(req.Checks, parseSmokeCheck(c))
			}
		case "on-failure":
			if raw != "notify" && raw != "rollback" {
				err = newValidationError("--on-failure must be notify or rollback, got %q", raw)
				return
			}
			req.OnFailure = raw
		case "attempts":
			req.Attempts, err = optionalInt(fl.Name, raw, raw == inheritValue)
		case "timeout":
			req.Timeout, err = optionalDuration(fl.Name, raw, raw == inheritValue)
		}
	})
	return err
}

// parseSmokeCheck splits PATH=STATUS at the last "=", and only when what
// follows looks like a status, so "/search?q=a" stays one path.
func parseSmokeCheck(raw string) apiclient.SmokeCheck {
	i := strings.LastIndex(raw, "=")
	if i < 0 || i == len(raw)-1 || strings.Trim(raw[i+1:], "0123456789,-") != "" || strings.Contains(raw[:i], "?") {
		return apiclient.SmokeCheck{Path: raw}
	}
	return apiclient.SmokeCheck{Path: raw[:i], Status: raw[i+1:]}
}

func printSmokeChecks(w io.Writer, r apiclient.SmokeChecksResource) {
	state := "off"
	if r.Enabled {
		state = "on, from the next deploy"
	}
	_, _ = fmt.Fprintf(w, "smoke checks:  %s\n", state)
	if len(r.Checks) == 0 {
		_, _ = fmt.Fprintln(w, "no paths yet, add one with --check /health")
		return
	}
	onFailure := "send an alert"
	if r.OnFailure == "rollback" {
		onFailure = "roll back to the previous release"
	}
	_, _ = fmt.Fprintf(w, "on failure:    %s\n", onFailure)
	_, _ = fmt.Fprintf(w, "counts after:  %d failed rounds in a row, one every %s\n", r.Effective.Attempts, r.Effective.Interval)
	_, _ = fmt.Fprintf(w, "timeout:       %s per path\n", r.Effective.Timeout)
	for _, c := range r.Checks {
		want := c.Status
		if c.Contains != "" {
			want += fmt.Sprintf(" and body containing %q", c.Contains)
		}
		_, _ = fmt.Fprintf(w, "  %s  expects %s\n", c.Path, want)
	}
}

func printSmokeRun(w io.Writer, r apiclient.SmokeRunResource) {
	_, _ = fmt.Fprintf(w, "%s (%s): %s\n", r.Status, r.Trigger, sanitizeServerText(r.Message))
	for _, c := range r.Results {
		detail := c.Error
		if detail == "" {
			detail = fmt.Sprintf("%d in %dms", c.Code, c.LatencyMs)
			if c.Code == 0 {
				detail = fmt.Sprintf("answered in %dms", c.LatencyMs)
			}
		}
		_, _ = fmt.Fprintf(w, "  %-7s  %s  %s\n", c.Outcome, sanitizeServerText(c.Path), sanitizeServerText(detail))
	}
}

func printDeploySmoke(w io.Writer, r apiclient.DeploySmokeResource) {
	switch r.State {
	case "off":
		_, _ = fmt.Fprintf(w, "%s: smoke checks are off for this app\n", r.DeployID)
	case "pending":
		_, _ = fmt.Fprintf(w, "%s: waiting for the smoke checks to finish\n", r.DeployID)
	case "none":
		_, _ = fmt.Fprintf(w, "%s: not checked after its deploy\n", r.DeployID)
	default:
		_, _ = fmt.Fprintf(w, "%s: %s\n", r.DeployID, r.State)
	}
	for _, run := range r.Runs {
		printSmokeRun(w, run)
	}
}

func appsSmokeUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps smoke get <name> [flags]       paths checked after every deploy
  %[1]s apps smoke set <name> [flags]       turn the checks on and change them
  %[1]s apps smoke off <name> [flags]       turn the checks off, keeping the paths
  %[1]s apps smoke run <name> [flags]       check the running app once, now
  %[1]s apps smoke result <name> [flags]    what the checks of one deploy found

After a release takes traffic, every path is requested from the app itself. A
path that keeps answering with another status fails the check: the alert
channels are told, or with --on-failure rollback the previous release comes
back. An app that cannot be reached at all is skipped, never rolled back.
"run" never rolls back and exits %[5]d unless every path passed.
"result" exits %[5]d for a failed or skipped result. With --wait it exits %[5]d
unless the result is passed, and %[6]d when none arrived in time.

Set flags:
  --check PATH[=STATUS]    repeatable, e.g. --check /health=200 --check /login
                           (STATUS defaults to 200-399; replaces the list)
  --contains TEXT          text every checked body must hold, "" removes it
  --on-failure ACTION      notify or rollback
  --attempts N             failed rounds in a row before it counts, or default
  --timeout D              how long one path may take, e.g. 5s, or default
  --from-health            check the http readiness path; replaces the list

Result flags:
  --deploy ID              deploy id (default: latest)
  --wait                   wait until the deploy has a result
  --timeout D              with --wait: how long to wait (default 5m)

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, exitDeployNotHealthy, exitDeployTimeout)
}
