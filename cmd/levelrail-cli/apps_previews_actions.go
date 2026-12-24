package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsPreviewsAction runs redeploy, stop or wake for one preview. Only redeploy takes --sha and --wait.
func runAppsPreviewsAction(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 35f38fb697d8
	cmdName := "apps previews " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cmdName, "print the preview as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsActionUsage(prog, verb)) }
	var (
		sha      *string
		waitP    *bool
		timeoutP *string
	)
	if verb == "redeploy" {
		sha = fs.String("sha", "", "must match the preview's recorded head commit; omit to use it")
		waitP, timeoutP = opWaitFlags(fs, "rebuilt preview is healthy")
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	positional := fs.Args()
	if len(positional) != 2 {
		_, _ = fmt.Fprintf(stderr, "%s: %s requires an app name and a pr number\n\n", prog, cmdName)
		_, _ = fmt.Fprint(stderr, appsPreviewsActionUsage(prog, verb))
		return exitUsage
	}
	appName := positional[0]
	prNumber, err := strconv.Atoi(positional[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("pr number must be an integer"))
	}
	var waitTimeout time.Duration
	if waitP != nil && *waitP {
		d, derr := parseOpTimeout(*timeoutP)
		if derr != nil {
			return reportError(stdout, stderr, jsonOut, derr)
		}
		waitTimeout = d
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var p previewEnvironmentResource
	switch verb {
	case "redeploy":
		p, err = client.RedeployPreviewEnvironment(ctx, appName, prNumber, *sha)
	case "stop":
		p, err = client.StopPreviewEnvironment(ctx, appName, prNumber)
	default:
		p, err = client.WakePreviewEnvironment(ctx, appName, prNumber)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s preview for app %q pr #%d: %w", verb, appName, prNumber, err))
	}
	if waitP != nil && *waitP {
		return waitedPreviewRedeploy(client, appName, prNumber, p, waitTimeout, jsonOut, of, stdout, stderr)
	}
	return writeScheduledTaskResult(stdout, stderr, of, p, func() {
		_, _ = fmt.Fprintf(stdout, "preview %s %s\n", p.PreviewAppID, previewActionState(verb, p))
	})
}

func previewActionState(verb string, p previewEnvironmentResource) string {
	switch {
	case verb == "redeploy":
		return "redeploying"
	case p.Stopped:
		return "stopped"
	}
	return "running"
}

func waitedPreviewRedeploy(client *apiclient.Client, appName string, prNumber int, p previewEnvironmentResource, timeout time.Duration, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	final, code, err := waitForOperation(context.Background(), timeout, waitPollInterval, p, func(v previewEnvironmentResource) string { return previewWaitState(v.Status) },
		func(ctx context.Context) (previewEnvironmentResource, bool, error) {
			list, lerr := client.ListPreviewEnvironments(ctx, appName)
			if lerr != nil {
				return p, false, lerr
			}
			for _, v := range list {
				if v.PRNumber == prNumber {
					return v, true, nil
				}
			}
			return p, false, nil
		})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for preview of app %q pr #%d: %w", appName, prNumber, err))
	}
	out := waitedPreview{previewEnvironmentResource: final}
	if code == exitOK && final.Domain != "" {
		out.URL = domainURLBuilder(context.Background(), client)(final.Domain)
	}
	if rc := writeScheduledTaskResult(stdout, stderr, of, out, func() {
		_, _ = fmt.Fprintf(stdout, "preview %s %s %s\n", final.PreviewAppID, waitedStatus(final.Status, code), out.URL)
	}); rc != exitOK {
		return rc
	}
	return code
}

func appsPreviewsActionUsage(prog, verb string) string {
	desc := map[string]string{
		"redeploy": "Rebuilds one preview at its recorded head commit (or the image it runs) and edits the\npull request comment as a push would. A held fork preview must be approved instead.",
		"stop":     "Stops the preview's containers without removing it. Its expiry clock keeps running.",
		"wake":     "Starts a stopped preview again. A preview that is not stopped is left as it is.",
	}[verb]
	extra, extraFlags := "", ""
	if verb == "redeploy" {
		extra = " [--sha S] [--wait] [--timeout 5m]"
		extraFlags = `  --sha string            must match the preview's recorded head commit; omit to use it
  --wait                  block until the rebuilt preview is healthy; exit 0 healthy, 5 failed or held, 6 timed out
  --timeout string        with --wait, give up and exit 6 after this long (default 5m)
`
	}
	return fmt.Sprintf(`Usage:
  %[1]s apps previews %[5]s <app-name> <pr-number>%[6]s [flags]

%[7]s Needs the deploy ability.

Flags:
%[8]s  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                  print the preview as JSON to stdout and nothing else
  --output string         output format: json, ndjson, yaml, table, wide, text or name
  --query string          JMESPath expression to filter the result before printing
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, verb, extra, desc, extraFlags)
}
