package main

import (
	"context"
	"fmt"
	"io"
)

// runDatabasesStart implements "databases start <name>": POST /api/v1/databases/{name}/start.
// It clears the suspended flag set by "databases stop".
func runDatabasesStart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases start", "print the database as JSON to stdout and nothing else", stderr)
	action := databaseAction{prog: prog, verb: "start"}
	action.wait, action.timeout = opWaitFlags(fs, "start")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesStartUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "databases start", "database name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if err := action.checkTimeout(); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	started, err := client.StartDatabase(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start database %q: %w", name, err))
	}
	return action.finish(client, started, jsonOut, of, stdout, stderr)
}

func databasesStartUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases start <name> [flags]

Clears a stopped database's suspended flag, letting the reconciler bring
its container back against the same data volume.

Flags:
  --wait                    block until the start finishes; exit 5 failed, 6 timed out
  --timeout string       with --wait, give up after this long (default 5m)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the database as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
