package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Stop only sets a suspended flag; the reconciler stops the container on its next pass.
func runAppsStop(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps stop", "print the app as JSON to stdout and nothing else", stderr)
	var queueOffline bool
	fs.BoolVar(&queueOffline, "queue-while-offline", false, "if the app's node is offline, record the change as pending and apply it when the node returns (default: refuse)")
	wait, waitTimeout := opWaitFlags(fs, "app has stopped")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsStopUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "apps stop", "app name")
	if !ok {
		return exitUsage
	}

	waiter := appPowerWait{prog: prog, verb: "stop", wait: wait, timeout: waitTimeout}
	if err := waiter.check(queueOffline); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	stopped, err := appAction(context.Background(), client, name, "stop", queueOffline, func() (apiclient.AppResource, error) { return client.StopApp(context.Background(), name) })
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("stop app %q: %w", name, err))
	}

	return waiter.finish(client, stopped, jsonOut, of, stdout, stderr, func() {
		if !*wait {
			_, _ = fmt.Fprintf(stderr, "app %q stop requested; reconcile is asynchronous, check \"%s apps status %s\"\n", stopped.Name, prog, stopped.Name)
		}
		printAppHuman(stdout, stopped)
	})
}

func appsStopUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps stop <name> [flags]

Stops an app's running container without changing its desired state.
Reversed with "%[1]s apps start <name>".

Flags:
  --wait                  block until the app has stopped; exit 0 stopped, 5 failed, 6 timed out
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
