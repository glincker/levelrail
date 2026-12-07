package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// runAppsDeploysShare implements "apps deploys share|shares|unshare".
func runAppsDeploysShare(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6eddb86c1fba
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps deploys "+verb, "print the result as JSON to stdout and nothing else", stderr)
	ttl := fs.String("ttl", "1h", "how long the link works (share only, at most the sharing.max_ttl setting)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsDeploysShareUsage(prog, verb)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	want, label := 1, "an app name"
	switch verb {
	case "share":
		want, label = 2, "an app name and a deploy attempt id"
	case "unshare":
		want, label = 2, "an app name and a share id"
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps deploys "+verb, label, want)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	name := rest[0]

	switch verb {
	case "share":
		made, err := client.CreateDeployLogShare(ctx, name, rest[1], *ttl)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("share deploy %q of app %q: %w", rest[1], name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, made, func() {
			_, _ = fmt.Fprintf(stdout, "%s\nshare %s, expires %s (shown once, anyone with the link can read the masked log)\n", made.URL, made.ID, made.ExpiresAt.Format("2006-01-02 15:04 MST"))
		})
	case "shares":
		list, err := client.ListDeployLogShares(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list deploy log links of app %q: %w", name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, list, func() {
			if !list.Enabled {
				_, _ = fmt.Fprintln(stdout, "deploy log links are off (sharing.deploy_logs_enabled)")
				return
			}
			for _, s := range list.Shares {
				_, _ = fmt.Fprintf(stdout, "%s  deploy %s  expires %s  views %d\n", s.ID, s.DeployID, s.ExpiresAt.Format("2006-01-02 15:04 MST"), s.ViewCount)
			}
			if len(list.Shares) == 0 {
				_, _ = fmt.Fprintln(stdout, "no active links")
			}
		})
	default:
		if err := client.RevokeDeployLogShare(ctx, name, rest[1]); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("revoke share %q of app %q: %w", rest[1], name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"revoked": rest[1]}, func() {
			_, _ = fmt.Fprintf(stdout, "share %s revoked\n", rest[1])
		})
	}
}

func appsDeploysShareUsage(prog, verb string) string {
	synopsis := map[string]string{
		"share":   "share <name> <deploy-id> [--ttl 1h]",
		"shares":  "shares <name>",
		"unshare": "unshare <name> <share-id>",
	}[verb]
	what := map[string]string{
		"share":   "Creates an expiring, revocable link to one deploy log that opens without an account. Secrets and the app's env values are masked. The link is shown once.",
		"shares":  "Lists the active share links of an app, never their tokens.",
		"unshare": "Revokes a share link at once.",
	}[verb]
	return fmt.Sprintf(`Usage:
  %[1]s apps deploys %[2]s [flags]

%[3]s
Needs the sharing.deploy_logs_enabled setting (off by default).

Flags:
  --ttl string             link lifetime for share (default 1h)
  --token string           API token (default: %[4]s env var, then the credentials file)
  --api-url string         control plane base URL (default: %[5]s env var, then %[6]s)
  --profile string         named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                   print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, strings.TrimSpace(synopsis), what, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
