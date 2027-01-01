package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

// runAppsDeploysFailed implements "apps deploys failed [--since 24h] [--retry]".
func runAppsDeploysFailed(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps deploys failed", "print the failed deploys as a JSON array to stdout and nothing else", stderr)
	var since string
	fs.StringVar(&since, "since", "", "only deploys that failed within this window, a Go duration such as 24h (default: server default)")
	var retry retryFailedFlags
	retry.register(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsDeploysFailedUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintf(stderr, "%s: apps deploys failed takes no arguments\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	if err := retry.validate(); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if since != "" {
		if d, err := time.ParseDuration(since); err != nil || d <= 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("--since must be a positive duration such as 24h"))
		}
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	failed, err := client.ListFailedDeploys(context.Background(), since)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list failed deploys: %w", err))
	}
	if !retry.retry {
		return writeResult(stdout, stderr, of, failed, func() {
			printFailedDeploysTable(stdout, prog, failed)
			if hint := retryHint(prog, failed); hint != "" {
				_, _ = fmt.Fprintln(stdout, hint)
			}
		})
	}
	results, err := retryFailedDeploys(context.Background(), client, prog, since, retry, failed, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	// Per app lines already went to stderr while each one ran.
	if code := writeResult(stdout, stderr, of, results, func() { printRetrySummary(stdout, results) }); code != exitOK {
		return code
	}
	return redeployExitCode(results)
}

// maxFailedNextLines keeps the hints under the table shorter than the table.
const maxFailedNextLines = 5

func printFailedDeploysTable(out io.Writer, prog string, failed []failedDeployResource) {
	if len(failed) == 0 {
		_, _ = fmt.Fprintln(out, "no failed deploys")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tDEPLOY ID\tCAUSE\tIMAGE\tLAST GOOD IMAGE\tSTARTED\tERROR")
	for _, f := range failed {
		cause := ""
		if f.Failure != nil {
			cause = f.Failure.Code
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", f.ServiceName, f.ID, orDash(cause), f.Image, orDash(f.LastGoodImage), f.StartedAt.Format(time.RFC3339), orDash(attemptErrorText(f.DeployAttemptResource)))
	}
	_ = tw.Flush()
	printFailedDeploysNext(out, prog, failed)
}

func printFailedDeploysNext(out io.Writer, prog string, failed []failedDeployResource) {
	for i, f := range failed {
		if i == maxFailedNextLines {
			_, _ = fmt.Fprintf(out, "%d more failed apps, show each with: %s apps deploys show <name>\n", len(failed)-i, prog)
			break
		}
		printNext(out, nextCommand(prog, "apps", "deploys", "show", f.ServiceName, f.ID))
	}
	seen := map[string]bool{}
	for _, f := range failed {
		if f.Failure == nil || seen[f.Failure.Code] {
			continue
		}
		seen[f.Failure.Code] = true
		_, _ = io.WriteString(out, explainHintLine(prog, f.Failure.Code))
	}
}

func printRetrySummary(out io.Writer, results []actionResult) {
	if len(results) == 0 {
		_, _ = fmt.Fprintln(out, "nothing to retry")
		return
	}
	for _, r := range results {
		_, _ = fmt.Fprintf(out, "%s: %s: %s\n", r.ID, r.Status, r.Detail)
		if r.Next != "" {
			_, _ = fmt.Fprintf(out, "    next: %s\n", r.Next)
		}
	}
}

func appsDeploysFailedUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps deploys failed [--since 24h] [flags]
  %[1]s apps deploys failed --retry [--code CODE] [--dry-run] [--yes] [flags]

Lists every app's latest failed deploy attempt in the window, with the
image of its newest good deploy so a rollback target is one copy away
("apps rollback <name> --image IMAGE").

--retry groups the failures by cause, shows the plan, asks, then retries one
deploy at a time and waits for each. Without --code only outage causes run:
registry rate limit, registry push, git host and Docker. disk_full and
node_out_of_room need --code. Apps that are stopped, protected or have a newer
deploy are skipped. A failed build is rebuilt from its branch, which can be
newer than the failed commit. It stops after two retries in a row fail with
the same outage cause.

Flags:
  --since string          only deploys that failed within this window, e.g. 24h (default: server default)
  --retry                 retry the deploys an outage broke
  --code string           with --retry: retry only this failure code
  --dry-run               with --retry: show the plan, change nothing
  --yes                   with --retry: run the plan without asking
  --timeout duration      with --retry: how long to wait for each deploy (default 10m)
  --poll-interval duration  with --retry: how often to re-check (default 3s)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the failed deploys as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
