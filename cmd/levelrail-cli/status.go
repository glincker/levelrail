package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

// Top-level because it reports the control plane's own Docker reachability, not a per-node signal.
func runStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "silence":
			return runStatusSilence(prog, args[1:], stdout, stderr, lookupEnv)
		case "silences":
			return runStatusSilences(prog, args[1:], stdout, stderr, lookupEnv)
		case "unsilence":
			return runStatusUnsilence(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "status", "print status as JSON to stdout and nothing else", stderr)
	wo := registerWatch(fs, lookupEnv)
	allProfilesP := registerAllProfiles(fs)
	allAppsP := fs.Bool("apps", false, "list every app with its health, running commit, last deploy and URL")
	failOnP := fs.String("fail-on", "", "unhealthy: exit 1 when an app is failing (needs --apps or an app name)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, statusUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	appView := fs.NArg() > 0 || *allAppsP
	if *failOnP != "" && (*failOnP != "unhealthy" || !appView) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--fail-on takes unhealthy, with an app name or --apps"))
	}
	if appView {
		if fs.NArg() > 1 || (fs.NArg() == 1 && *allAppsP) || *allProfilesP {
			return reportError(stdout, stderr, jsonOut, newValidationError("status takes one app name, or --apps for all of them, and neither works with --all-profiles"))
		}
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		return runStatusApps(prog, fs.Arg(0), client, wo, *failOnP != "", stdout, stderr, jsonOut, of)
	}

	if *allProfilesP {
		return wo.run(stdout, jsonOut, func() int {
			results, err := runAcrossProfiles(prog, lookupEnv, func(c *Client) (any, error) {
				return c.GetSystemStatus(context.Background())
			})
			if err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
			return renderAcrossProfiles(stdout, stderr, of, results, func(data any) {
				if st, ok := data.(systemStatusResource); ok {
					printSystemStatusHuman(stdout, st)
				}
			})
		})
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	cfg := statusConfigFromEnv(lookupEnv)
	fetch := func(ctx context.Context) (statusSummary, error) { return collectStatusSummary(ctx, client, cfg) }
	if wo.watch {
		ctx, stop := statusWatchContext()
		defer stop()
		st := errorStyler(stdout, jsonOut)
		return runStatusWatch(ctx, stdout, stderr, realStatusDeps(stdout), cfg, wo.interval, jsonOut, st, prog, fetch)
	}

	sum, err := fetch(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get system status: %w", err))
	}
	if sum.Server.Version != "" {
		recordServerVersion(prog, resolveAPIURL(apiURLFlag, lookupEnv, prog, resolveProfile(profileFlag, lookupEnv)), sum.Server.Version)
	}
	st := errorStyler(stdout, jsonOut)
	return writeResult(stdout, stderr, of, sum, func() {
		printStatusSummary(stdout, st, prog, sum, time.Now(), nil)
		_, _ = fmt.Fprintln(stdout)
		printLegacyStatus(stdout, prog, sum)
	})
}

func statusUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s status [flags]
  %[1]s status <app> [flags]
  %[1]s status --apps [flags]

With an app name, shows that app's health, the commit serving traffic, the
last deploy and its URLs. --apps shows the same for every app, one per line,
failed apps first. Without either, the server view:

One-screen summary: server, apps by state, the last deploys and firing
alerts, then the control plane's own configured signals (including whether
its local Docker daemon is reachable). A failing section prints
"unavailable (reason)"; only an unreachable server fails the command.

Flags:
  --apps                   every app with its health, running commit, last deploy and URL
  --fail-on unhealthy      exit 1 when an app is failing; with --watch, stop at the first failure
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --all-profiles       run against every saved profile, each row tagged with its profile
  --watch                  redraw on an interval until Ctrl+C (terminal only, min 2s)
  --interval duration  redraw interval with --watch (env LEVELRAIL_WATCH_INTERVAL, default 5s)
  --json                    print status as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
