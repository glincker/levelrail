package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsDeploysShow implements "apps deploys show <name> [deploy-id]".
func runAppsDeploysShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps deploys show", "print the deploy attempt as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsDeploysShowUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) < 1 || len(rest) > 2 {
		_, _ = fmt.Fprintf(stderr, "%s: apps deploys show requires an app name and an optional deploy id\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	name, deployID := rest[0], "latest"
	if len(rest) == 2 {
		deployID = rest[1]
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	attempt, err := client.GetDeploy(context.Background(), name, deployID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get deploy %q for app %q: %w", deployID, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, attempt, func() {
		printDeployAttemptDetail(stdout, attempt)
		printDeployResume(stdout, prog, attempt)
		// Phases are best effort: an older control plane simply lacks them.
		if ph, perr := client.GetDeployPhases(context.Background(), attempt.ID); perr == nil && len(ph.Phases) > 0 {
			printDeployPhases(stdout, ph)
		}
	})
}

func printDeployPhases(w io.Writer, ph apiclient.DeployPhases) {
	_, _ = fmt.Fprintln(w, "\nphases:")
	for _, p := range ph.Phases {
		line := fmt.Sprintf("  %-13s %-8s", p.Phase, p.Status)
		if p.DurationMS != nil {
			line += " " + (time.Duration(*p.DurationMS) * time.Millisecond).Round(time.Second).String()
		}
		if p.TypicalMS != nil {
			line += " (usually " + (time.Duration(*p.TypicalMS) * time.Millisecond).Round(time.Second).String() + ")"
		}
		_, _ = fmt.Fprintln(w, line)
	}
	if line := deployETALine(ph); line != "" {
		_, _ = fmt.Fprintf(w, "  %s\n", line)
	}
}

// deployETALine is the single short ETA sentence, empty when there is no estimate.
func deployETALine(ph apiclient.DeployPhases) string {
	if ph.ETASeconds == nil && ph.ETAMS != nil && ph.ETABasis == "" {
		// Older control plane: only the millisecond estimate exists.
		return fmt.Sprintf("about %s left", (time.Duration(*ph.ETAMS) * time.Millisecond).Round(time.Second))
	}
	if ph.ETASeconds == nil || ph.ETABasis == "" || ph.ETABasis == "none" {
		return ""
	}
	left := (time.Duration(*ph.ETASeconds) * time.Second).String()
	if *ph.ETASeconds == 0 {
		left = "a moment"
	}
	basis := fmt.Sprintf("your last %d deploys", ph.Samples)
	if ph.ETABasis == "platform_history" {
		basis = fmt.Sprintf("the last %d deploys on this server", ph.Samples)
	}
	return fmt.Sprintf("about %s left, based on %s", trimDurationZeros(left), basis)
}

// trimDurationZeros turns Go's "1m0s" into "1m"; other durations are unchanged.
func trimDurationZeros(d string) string {
	if strings.HasSuffix(d, "m0s") {
		return strings.TrimSuffix(d, "0s")
	}
	return d
}

func printDeployAttemptDetail(w io.Writer, a deployAttemptResource) {
	_, _ = fmt.Fprintf(w, "deploy:   %s\napp:      %s\nstatus:   %s\nimage:    %s\n", a.ID, a.ServiceName, a.Status, unpinnedImage(a.Image))
	if a.CommitSHA != "" {
		_, _ = fmt.Fprintf(w, "commit:   %s\n", a.CommitSHA)
	}
	if p := a.Provenance; p != nil {
		_, _ = fmt.Fprintf(w, "built by: %s\nsource:   %s\n", orDash(p.Builder), provenanceSource(p))
	}
	_, _ = fmt.Fprintf(w, "started:  %s\n", a.StartedAt.Format(time.RFC3339))
	if a.FinishedAt != nil {
		_, _ = fmt.Fprintf(w, "finished: %s\n", a.FinishedAt.Format(time.RFC3339))
	}
	if r := a.Retry; r != nil {
		line := fmt.Sprintf("retry:    %d of %d, after %s", r.Attempt, r.Max, r.Code)
		if r.NextAt != nil {
			line += ", next at " + r.NextAt.Format(time.RFC3339)
		}
		_, _ = fmt.Fprintln(w, line)
	}
	if a.RerunOf != "" {
		_, _ = fmt.Fprintf(w, "rerun of: %s\n", a.RerunOf)
	}
	if a.Failure != nil {
		_, _ = fmt.Fprintln(w)
		printDeployFailure(w, a.Failure)
	}
}

// printDeployResume says what a control plane restart left of this deploy, matched on the server's reason text.
func printDeployResume(w io.Writer, prog string, a deployAttemptResource) {
	switch {
	case strings.HasPrefix(a.Reason, "recovered: the control plane restarted"):
		_, _ = fmt.Fprintln(w, "resumed:  after a control plane restart the rollout continued, nothing to do")
	case strings.HasPrefix(a.Reason, "interrupted: the control plane restarted"):
		from := "--image " + unpinnedImage(a.Image)
		switch {
		case a.CommitSHA != "":
			from = "--commit " + a.CommitSHA
		case a.Image == "":
			from = "--latest"
		}
		_, _ = fmt.Fprintf(w, "resumed:  no, a control plane restart interrupted this deploy; some of its changes may already be applied\nretry:    %s apps deploy %s %s\n", prog, a.ServiceName, from)
	}
}

// printDeployFailure renders the shared failure object for humans.
func printDeployFailure(w io.Writer, f *apiclient.DeployFailure) {
	_, _ = fmt.Fprintf(w, "failure:  %s (retryable: %t)\n  cause:  %s\n", f.Code, f.Retryable, f.Cause)
	if f.FailingStep != "" {
		_, _ = fmt.Fprintf(w, "  step:   %s\n", f.FailingStep)
	}
	_, _ = fmt.Fprintf(w, "  fix:    %s\n  docs:   %s\n", f.SuggestedFix, f.DocsURL)
	for _, fx := range f.Fixes {
		_, _ = fmt.Fprintf(w, "  match:  %s (%s): %s\n", fx.Code, fx.Kind, fx.Hint)
	}
	if f.LogExcerpt != "" {
		_, _ = fmt.Fprintf(w, "  log excerpt:\n%s\n", indentLines(safeLogText(f.LogExcerpt), "    "))
	}
}

func appsDeploysShowUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps deploys show <name> [deploy-id] [flags]

Shows one deploy attempt (the newest when deploy-id is omitted). When the
deploy failed or is blocked, it includes the structured failure object:
code, cause, failing step, a capped and redacted log excerpt, suggested
fix, docs link and whether a retry can help. The same object is returned
by the API and the MCP get_deploy tool.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the deploy attempt as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// provenanceSource is the attested source and commit, flagged when the commit differs from the deployed one.
func provenanceSource(p *apiclient.DeployProvenance) string {
	out := orDash(p.SourceURI)
	if p.Commit != "" {
		out += " @ " + p.Commit
	}
	if p.Match != nil && !*p.Match {
		out += " (differs from the deployed commit)"
	}
	return out
}
