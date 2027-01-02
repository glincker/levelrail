package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Clears the suspended flag set by apps stop, so the reconciler restarts the container.
func runAppsStart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps start", "print the app as JSON to stdout and nothing else", stderr)
	var queueOffline bool
	fs.BoolVar(&queueOffline, "queue-while-offline", false, "if the app's node is offline, record the change as pending and apply it when the node returns (default: refuse)")
	var release, yes bool
	fs.BoolVar(&release, "release-changes", false, "also release the saved changes, without approval (admin only)")
	fs.BoolVar(&yes, "yes", false, "with --release-changes, skip the question")
	wait, waitTimeout := opWaitFlags(fs, "app is ready")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsStartUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "apps start", "app name")
	if !ok {
		return exitUsage
	}

	if release && queueOffline {
		return reportError(stdout, stderr, jsonOut, newValidationError("--release-changes and --queue-while-offline cannot be used together"))
	}

	waiter := appPowerWait{prog: prog, verb: "start", wait: wait, timeout: waitTimeout}
	if err := waiter.check(queueOffline); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	start := func() (apiclient.AppResource, error) { return client.StartApp(context.Background(), name) }
	if release {
		plan, err := confirmReleasePlan(context.Background(), client, name, yes, stderr)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("start app %q: %w", name, err))
		}
		if plan != "" {
			start = func() (apiclient.AppResource, error) {
				return client.StartAppReleasing(context.Background(), name, plan)
			}
		}
	}
	started, err := appAction(context.Background(), client, name, "start", queueOffline, start)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start app %q: %w", name, err))
	}

	return waiter.finish(client, started, jsonOut, of, stdout, stderr, func() {
		if !*wait {
			_, _ = fmt.Fprintf(stderr, "app %q start requested; reconcile is asynchronous, check \"%s apps status %s\"\n", started.Name, prog, started.Name)
		}
		if started.ReleasedSavedChanges {
			_, _ = fmt.Fprintln(stderr, "its saved changes were released without approval")
		}
		if started.StartedOnRelease {
			_, _ = fmt.Fprintf(stderr, "it starts with the settings of its last release; %d saved change(s) still wait for a deploy (see: %s apps inspect %s pending-changes)\n", started.SavedChangesWaiting, prog, started.Name)
		}
		printAppHuman(stdout, started)
	})
}

// confirmReleasePlan shows which saved changes a releasing start makes live and returns the plan that binds the
// start to them. An empty plan means the server keeps no released settings to choose from.
func confirmReleasePlan(ctx context.Context, client *Client, name string, yes bool, stderr io.Writer) (string, error) {
	pending, err := client.GetPendingChanges(ctx, name)
	if err != nil {
		return "", err
	}
	rel := pending.Released
	if rel == nil {
		return "", nil
	}
	if !rel.CanRelease {
		return "", newValidationError("releasing saved changes without approval needs an admin (root) token; without --release-changes the app starts with its last released settings")
	}
	_, _ = fmt.Fprintf(stderr, "%s\nreleases now: %s\n", rel.Message, describePendingChanges(apiclient.PendingChanges{Changes: rel.Changes}))
	return rel.Plan, confirmAction(stdinSource, stderr, fmt.Sprintf("Release these changes of %s without approval and start it", name), yes, "--yes")
}

func appsStartUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps start <name> [flags]

Starts an app previously stopped with "%[1]s apps stop <name>".

In an environment that needs deploy approval, an app with saved changes starts
with the settings of its last release and the changes keep waiting for a
deploy. --release-changes shows the changes and releases them too (admin only).
An app that was never deployed since released settings are kept is refused
instead, and an admin start releases its changes.

Flags:
  --release-changes       also release the saved changes, without approval (admin only)
  --yes                   with --release-changes, skip the question
  --wait                  block until the app is ready; exit 0 ready, 5 failed, 6 timed out
  --timeout duration      with --wait, give up after this long (default 5m)
  --queue-while-offline   if the app's node is offline, record the change as pending (default: refuse)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the app as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
