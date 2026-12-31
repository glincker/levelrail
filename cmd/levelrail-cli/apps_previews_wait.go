package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// previewStalePending keeps a wait going while the preview is still at an older commit.
const previewStalePending = "pending"

func runAppsPreviewsWait(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 34e4233d1a36
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews wait", "print the preview as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsWaitUsage(prog)) }
	sha := fs.String("sha", "", "wait for this head commit, full or a prefix")
	timeoutStr := fs.String("timeout", "5m", "give up and exit 6 after this long")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	positional := fs.Args()
	if len(positional) != 2 {
		_, _ = fmt.Fprint(stderr, appsPreviewsWaitUsage(prog))
		return exitUsage
	}
	appName := positional[0]
	pr, err := strconv.Atoi(positional[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("pr number must be an integer"))
	}
	timeout, err := parseOpTimeout(*timeoutStr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	wantSHA := strings.ToLower(strings.TrimSpace(*sha))

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	start := apiclient.PreviewEnvironmentResource{AppName: appName, PRNumber: pr}
	final, code, werr := waitForOperation(context.Background(), timeout, waitPollInterval, start,
		func(v previewEnvironmentResource) string {
			if wantSHA != "" && !strings.HasPrefix(strings.ToLower(v.HeadSHA), wantSHA) {
				return previewStalePending
			}
			return previewWaitState(v.Status)
		},
		func(ctx context.Context) (previewEnvironmentResource, bool, error) {
			list, lerr := client.ListPreviewEnvironments(ctx, appName)
			if lerr != nil {
				return start, false, lerr
			}
			for _, v := range list {
				if v.PRNumber == pr {
					return v, true, nil
				}
			}
			return start, false, nil
		})
	if werr != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for preview of app %q pr #%d: %w", appName, pr, werr))
	}
	out := waitedPreview{previewEnvironmentResource: final}
	if code == exitOK {
		out.URL = previewOpenURL(final.Domain, domainURLBuilder(context.Background(), client))
	}
	if rc := writeResult(stdout, stderr, of, out, func() {
		switch {
		case code == exitOK && out.URL != "":
			_, _ = fmt.Fprintln(stdout, out.URL)
		case code == exitOK:
			_, _ = fmt.Fprintf(stderr, "preview of %q pr #%d is healthy and has no URL\n", appName, pr)
		case final.Status == "":
			_, _ = fmt.Fprintf(stderr, "timed out: no preview of %q pr #%d yet\n", appName, pr)
		default:
			_, _ = fmt.Fprintf(stderr, "preview of %q pr #%d: %s at %s %s\n", appName, pr, waitedStatus(final.Status, code), final.HeadSHA, final.StatusReason)
		}
	}); rc != exitOK {
		return rc
	}
	return code
}

func appsPreviewsWaitUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps previews wait <app-name> <pr-number> [--sha S] [--timeout 5m] [flags]

Waits for the preview of a pull request to be healthy and prints its URL. A
preview that does not exist yet is waited for. With --sha it keeps waiting
while the preview is still at another commit; without it, an already healthy
preview of an older commit returns at once.

Exit codes: 0 healthy, %[5]d failed or held for approval, %[6]d timed out.

Flags:
  --sha string            head commit to wait for, full or a prefix
  --timeout string        give up after this long (Go duration, default 5m)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                  print the preview as JSON to stdout and nothing else
  --output string         output format: json, ndjson, yaml, table, wide, text or name
  --query string          JMESPath expression to filter the result before printing
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, exitDeployFailed, exitDeployTimeout)
}
