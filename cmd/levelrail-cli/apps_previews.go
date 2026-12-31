package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsPreviews(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsPreviewsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsPreviewsUsage(prog))
		return exitOK
	case "list", "ls":
		return runAppsPreviewsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "create":
		return runAppsPreviewsCreate(prog, args[1:], stdout, stderr, lookupEnv)
	case "wait":
		return runAppsPreviewsWait(prog, args[1:], stdout, stderr, lookupEnv)
	case "teardown", "delete", "rm":
		return runAppsPreviewsTeardown(prog, args[1:], stdout, stderr, lookupEnv)
	case "open":
		return runAppsPreviewsOpen(prog, args[1:], stdout, stderr, lookupEnv)
	case "compare":
		return runAppsPreviewsCompare(prog, args[1:], stdout, stderr, lookupEnv)
	case "logs":
		return runAppsPreviewsLogs(prog, args[1:], stdout, stderr, lookupEnv)
	case "extend":
		return runAppsPreviewsExtend(prog, args[1:], stdout, stderr, lookupEnv)
	case "settings":
		return runAppsPreviewsSettings(prog, args[1:], stdout, stderr, lookupEnv)
	case "enable":
		return runAppsPreviewsSetEnabled(prog, args[1:], stdout, stderr, lookupEnv, true)
	case "disable":
		return runAppsPreviewsSetEnabled(prog, args[1:], stdout, stderr, lookupEnv, false)
	case "pr-status":
		return runAppsPreviewsPRStatus(prog, args[1:], stdout, stderr, lookupEnv)
	case "groups":
		return runAppsPreviewsGroups(prog, args[1:], stdout, stderr, lookupEnv)
	case "replay":
		return runAppsPreviewsReplay(prog, args[1:], stdout, stderr, lookupEnv)
	case "reset":
		return runAppsPreviewsReset(prog, args[1:], stdout, stderr, lookupEnv)
	case "queue":
		return runAppsPreviewsQueue(prog, args[1:], stdout, stderr, lookupEnv)
	case "idle":
		return runAppsPreviewsIdle(prog, args[1:], stdout, stderr, lookupEnv)
	case "sweep":
		return runAppsPreviewsSweep(prog, args[1:], stdout, stderr, lookupEnv)
	case "limits":
		return runAppsPreviewsLimits(prog, args[1:], stdout, stderr, lookupEnv)
	case "approve":
		return runAppsPreviewsApprove(prog, args[1:], stdout, stderr, lookupEnv)
	case "redeploy", "stop", "wake":
		return runAppsPreviewsAction(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps previews subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsPreviewsUsage(prog))
		return exitUsage
	}
}

func appsPreviewsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps previews list [app-name] [flags]                list previews for an app, or across every app
  %[1]s apps previews create <app-name> --pr N --image REF [flags]   deploy CI-built images as a preview (aliases: ls for list, rm for teardown)
  %[1]s apps previews limits [app-name] [flags]              show or change preview caps, fork policy and TTL
  %[1]s apps previews approve <app-name> <pr-number> --yes   deploy a held fork pull request once
  %[1]s apps previews teardown <app-name> <pr-number> [flags]   tear down one PR's preview right now (alias: delete)
  %[1]s apps previews redeploy <app-name> <pr-number> [--sha S] [--wait] [flags]   rebuild one preview at its recorded commit
  %[1]s apps previews stop <app-name> <pr-number> [flags]    stop one preview without removing it
  %[1]s apps previews wake <app-name> <pr-number> [flags]    start a stopped preview again
  %[1]s apps previews wait <app-name> <pr-number> [--sha S]    wait for a preview to be healthy and print its URL
  %[1]s apps previews open <app-name> <pr-number> [--print]   open one PR's preview URL in the browser
  %[1]s apps previews compare <app-name> <pr-number> [flags]   commit, image size, variables and limits next to production
  %[1]s apps previews logs <app-name> <pr-number> [--follow]   print or stream one preview's container logs
  %[1]s apps previews extend <app-name> <pr-number> --hours N [flags]   keep one preview past its TTL
  %[1]s apps previews settings <app-name> [flags]            show or change lifecycle, resource, database and exposure policy
  %[1]s apps previews replay <app-name> <pr-number>          compare captured requests with live
  %[1]s apps previews reset <app-name> <pr-number> --yes     delete and recreate the preview data
  %[1]s apps previews queue <app-name> [flags]               pull requests waiting for a slot
  %[1]s apps previews idle <app-name> [flags]                sleeping previews and the memory saved
  %[1]s apps previews enable <app-name> [flags]              opt an app into preview environments
  %[1]s apps previews disable <app-name> [flags]             opt an app back out
  %[1]s apps previews pr-status enable <app-name> [flags]    opt into one pull request comment and commit status per preview
  %[1]s apps previews pr-status disable <app-name> [flags]   opt back out
  %[1]s apps previews sweep [flags]                          tear down every stale preview now, across all apps
  %[1]s apps previews groups list [flags]                     list sibling previews by repository and pull request
  %[1]s apps previews groups teardown <repo> <pr-number> [flags]   tear down every preview of one group

A preview environment deploys automatically when a pull request opens
or gets new commits against a git-connected app with previews enabled,
and tears down automatically when that pull request closes or merges.
"teardown" is the manual safety net for a stuck build or a retry after
a partially-failed automatic teardown. "sweep" is the manual trigger for
the TTL fallback that runs automatically in the background: any preview
whose pull-request-closed webhook never arrived (a failed delivery, see
"apps webhook-deliveries") is torn down once it goes stale, "list"'s own
STALE column shows which ones a sweep would catch right now. A sweep also
retries removals that failed or were interrupted. "list"'s STATUS is
running, not running, asleep, stopped, expiring, removing or removal
failed, or the deploy status of a preview that is not live.
"pr-status" is independent of "enable"/"disable": once on, every preview
deploy/update posts a commit status (pending/success/failure) on the
pull request's head commit, and one PR comment is kept up to date with the
preview's state (building, ready, failed, removed), using the connected
provider. Pull requests from forks wait for "approve" unless the app's
policy ("limits --allow-forks") lets them deploy.

Run "%[1]s apps previews <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsPreviewsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews list", "print previews as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var (
		previews []previewEnvironmentResource
		err      error
	)
	if fs.NArg() == 0 {
		var overview apiclient.PreviewsOverview
		overview, err = client.ListAllPreviews(context.Background())
		previews = overview.Previews
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list previews: %w", err))
		}
	} else {
		appName, ok := requireOneArg(fs, stderr, prog, "apps previews list", "app name")
		if !ok {
			return exitUsage
		}
		previews, err = client.ListPreviewEnvironments(context.Background(), appName)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list previews for app %q: %w", appName, err))
		}
	}

	return writeResult(stdout, stderr, of, previews, func() { printPreviewEnvironmentsTable(stdout, prog, previews) })
}

// previewStateText is the state to show; an older server sends only the status.
func previewStateText(p previewEnvironmentResource) string {
	if p.State != "" {
		return strings.ReplaceAll(p.State, "_", " ")
	}
	return p.Status
}

func printPreviewEnvironmentsTable(out io.Writer, prog string, previews []previewEnvironmentResource) {
	if len(previews) == 0 {
		_, _ = fmt.Fprintln(out, "no active preview environments")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PR\tPREVIEW APP\tBRANCH\tSTATUS\tDOMAIN\tGATED\tUPDATED\tEXPIRES\tSTALE\tEPHEMERAL DATABASES\tISOLATED DATABASES\tREASON")
	for _, p := range previews {
		domain := p.Domain
		if domain == "" {
			domain = "-"
		}
		gated := "no"
		if p.Gated {
			gated = "yes"
		}
		stale := "no"
		if p.Stale {
			stale = "yes"
		}
		expires := p.ExpiresAt
		if expires == "" {
			expires = "-"
		}
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", p.PRNumber, p.PreviewAppID, p.Branch, previewStateText(p), domain, gated, p.UpdatedAt, expires, stale,
			previewEphemeralDatabasesSummary(p.EphemeralDatabases), previewDatabaseIsolationsSummary(p.DatabaseIsolations), orDash(flattenCell(p.StatusReason)))
	}
	_ = tw.Flush()
	for _, p := range previews {
		if p.State == "removal_failed" {
			_, _ = fmt.Fprintf(out, "%s: next: the preview sweep retries it, or run %s apps previews teardown %s %d\n", p.PreviewAppID, prog, p.AppName, p.PRNumber)
		}
		if p.MailURL != "" {
			_, _ = fmt.Fprintf(out, "%s: caught mail at %s in the dashboard\n", p.PreviewAppID, p.MailURL)
		}
	}
}

// previewDatabaseIsolationsSummary is previewEphemeralDatabasesSummary's
// own counterpart for isolated roles: "name(role@status)" per entry,
// "-" when there are none.
func previewDatabaseIsolationsSummary(rows []previewDatabaseIsolationResource) string {
	if len(rows) == 0 {
		return "-"
	}
	parts := make([]string, len(rows))
	for i, r := range rows {
		status := r.Status
		if status == "teardown_failed" {
			status = "teardown failed"
		}
		parts[i] = fmt.Sprintf("%s(%s@%s)", r.SourceKey, r.RoleName, status)
	}
	return strings.Join(parts, ", ")
}

// Compact per-row summary, since a table row has no room for the full preview detail.
func previewEphemeralDatabasesSummary(dbs []previewEphemeralDatabaseResource) string {
	if len(dbs) == 0 {
		return "-"
	}
	parts := make([]string, len(dbs))
	for i, d := range dbs {
		status := d.Ready.Label
		if d.Status == "teardown_failed" {
			status = "teardown failed"
		}
		parts[i] = fmt.Sprintf("%s(%s)", d.SourceKey, status)
	}
	return strings.Join(parts, ", ")
}

func appsPreviewsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps previews list [app-name] [flags]

Lists an app's pull-request preview environments, or those of every app
you can read when no app name is given.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print previews as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsPreviewsTeardown(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews teardown", "print {} to stdout on success instead of a plain confirmation", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsTeardownUsage(prog)) }
	allP := fs.Bool("all", false, "tear down every preview of the app")
	yesP := fs.Bool("yes", false, "with --all, do it; without it only the list is shown")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	positional := fs.Args()
	if *allP && len(positional) == 1 {
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		return runAppsPreviewsTeardownAll(context.Background(), client, positional[0], *yesP, jsonOut, of, stdout, stderr)
	}
	if *allP || len(positional) != 2 {
		_, _ = fmt.Fprintf(stderr, "%s: apps previews teardown requires an app name and a pr number\n\n", prog)
		_, _ = fmt.Fprint(stderr, appsPreviewsTeardownUsage(prog))
		return exitUsage
	}
	appName := positional[0]
	prNumber, err := strconv.Atoi(positional[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("pr number must be an integer"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	err = client.TeardownPreviewEnvironment(context.Background(), appName, prNumber)
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusMultiStatus {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview for app %q pr #%d is not fully removed: %w. next: the preview sweep retries it, or run %s apps previews teardown %s %d again", appName, prNumber, err, prog, appName, prNumber))
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("teardown preview for app %q pr #%d: %w", appName, prNumber, err))
	}

	return writeResult(stdout, stderr, of, map[string]any{}, func() {
		_, _ = fmt.Fprintf(stdout, "preview for app %q pr #%d torn down\n", appName, prNumber)
	})
}

func appsPreviewsTeardownUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps previews teardown <app-name> <pr-number> [flags]
  %[1]s apps previews teardown --all [--yes] <app-name>   every preview; without --yes only lists them

Tears down one pull request's preview environment right now: its
service(s), its databases, routes, mail inbox and variables, and its own
record. Idempotent, same as the automatic pull-request-closed teardown.
When something could not be removed the command fails and names it; the
preview stays listed as "removal failed" and the sweep retries it.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print {} to stdout on success instead of a plain confirmation
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsPreviewsSetEnabled(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), enabled bool) int {
	verb := "enable"
	if !enabled {
		verb = "disable"
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews "+verb, "print the resulting setting as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsSetEnabledUsage(prog, verb)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	appName, ok := requireOneArg(fs, stderr, prog, "apps previews "+verb, "app name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	result, err := client.SetPreviewEnabled(context.Background(), appName, enabled)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s previews for app %q: %w", verb, appName, err))
	}

	return writeResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "preview environments %sd for app %q\n", verb, appName)
	})
}

func appsPreviewsSetEnabledUsage(prog, verb string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps previews %[5]s <app-name> [flags]

Requires a connected git source (%[1]s does not expose connecting one
yet; use the dashboard's Git source card first).

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the resulting setting as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, verb)
}

func appsPreviewsPRStatusUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps previews pr-status enable <app-name> [flags]
  %[1]s apps previews pr-status disable <app-name> [flags]

Toggles whether a preview deploy/update posts a GitHub commit status
(pending while building, success with the preview URL once live, failure
if the deploy failed) and, on success or teardown, a PR comment. Uses
the connected GitHub App installation; independent of "enable"/
"disable", which toggle preview environments themselves.

Run "%[1]s apps previews pr-status <enable|disable> -h" for a verb's own flags.
`, prog)
}

func runAppsPreviewsPRStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsPreviewsPRStatusUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsPreviewsPRStatusUsage(prog))
		return exitOK
	case "enable":
		return runAppsPreviewsSetPRStatus(prog, args[1:], stdout, stderr, lookupEnv, true)
	case "disable":
		return runAppsPreviewsSetPRStatus(prog, args[1:], stdout, stderr, lookupEnv, false)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps previews pr-status subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsPreviewsPRStatusUsage(prog))
		return exitUsage
	}
}

func runAppsPreviewsSetPRStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), enabled bool) int {
	verb := "enable"
	if !enabled {
		verb = "disable"
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews pr-status "+verb, "print the resulting setting as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsPRStatusUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	appName, ok := requireOneArg(fs, stderr, prog, "apps previews pr-status "+verb, "app name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	result, err := client.SetPreviewPostPRComments(context.Background(), appName, enabled)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s preview pr-status for app %q: %w", verb, appName, err))
	}

	return writeResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "preview pr-status %sd for app %q\n", verb, appName)
	})
}

func runAppsPreviewsSweep(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews sweep", "print the swept count as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsSweepUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	result, err := client.SweepPreviewEnvironments(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("sweep preview environments: %w", err))
	}

	return writeResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "swept %d stale preview environment(s)\n", result.Swept)
	})
}

func appsPreviewsSweepUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps previews sweep [flags]

Tears down every preview environment, across every app, whose own
pull-request-closed webhook never arrived: the manual trigger for the
same TTL fallback that already runs automatically in the background.
Idempotent, same teardown path "teardown" and the automatic
pull-request-closed webhook both use.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the swept count as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsPreviewsCompare(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "apps previews compare"
	usage := fmt.Sprintf("Usage:\n  %s %s <app-name> <pr-number> [flags]\n\nShows one preview next to production. Variable names only, never values.\n%s", prog, label, commonFlagsHelp)
	var pos []string
	for len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		pos, args = append(pos, args[0]), args[1:]
	}
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	pos = append(pos, c.fs.Args()...)
	if len(pos) != 2 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	pr, err := strconv.Atoi(pos[1])
	if err != nil {
		return c.invalid("pr number must be an integer")
	}
	res, err := c.client.ComparePreview(context.Background(), pos[0], pr)
	if err != nil {
		return c.fail(fmt.Errorf("compare preview of %q pr #%d: %w", pos[0], pr, err))
	}
	return c.render(res, func() { printPreviewComparison(c.stdout, res) })
}

func printPreviewComparison(out io.Writer, res apiclient.PreviewComparison) {
	a, b := res.Production, res.Preview
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "\tPRODUCTION\tPREVIEW")
	_, _ = fmt.Fprintf(tw, "commit\t%s\t%s\n", orDash(a.CommitSHA), orDash(b.CommitSHA))
	_, _ = fmt.Fprintf(tw, "image\t%s\t%s\n", orDash(a.Image), orDash(b.Image))
	_, _ = fmt.Fprintf(tw, "image bytes\t%d\t%d\n", a.ImageBytes, b.ImageBytes)
	_, _ = fmt.Fprintf(tw, "memory bytes\t%d\t%d\n", a.MemoryBytes, b.MemoryBytes)
	_, _ = fmt.Fprintf(tw, "nano cpus\t%d\t%d\n", a.NanoCPUs, b.NanoCPUs)
	_, _ = fmt.Fprintf(tw, "replicas\t%d\t%d\n", a.Replicas, b.Replicas)
	_ = tw.Flush()
	if len(res.Variables) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out)
	_, _ = fmt.Fprintln(tw, "VARIABLE\tPRODUCTION\tPREVIEW")
	for _, v := range res.Variables {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", v.Name, orDash(v.Production), orDash(v.Preview))
	}
	_ = tw.Flush()
}
