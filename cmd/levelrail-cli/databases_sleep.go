package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesSleepVerb implements "databases sleep", "databases wake" and "databases sleep status".
func runDatabasesSleepVerb(verb, prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b13c49b2076f
	command := "databases " + verb
	if verb == "sleep" && len(args) > 0 && args[0] == "status" {
		verb, command, args = "status", "databases sleep status", args[1:]
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, command, "print the sleep state as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesSleepUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, command, "database name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	call := map[string]func(context.Context, string) (apiclient.DatabaseSleepResource, error){
		"sleep": client.SleepDatabase, "wake": client.WakeDatabase, "status": client.GetDatabaseSleep,
	}[verb]
	res, err := call(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", command, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printDatabaseSleep(stdout, res) })
}

func printDatabaseSleep(w io.Writer, s apiclient.DatabaseSleepResource) {
	state := "awake"
	switch {
	case s.Sleeping && s.Since != nil:
		state = "asleep since " + s.Since.Format(time.RFC3339)
	case s.Sleeping:
		state = "asleep"
	case s.Stopped:
		state = "stopped"
	}
	_, _ = fmt.Fprintf(w, "%s: %s\n", s.Name, state)
	for _, b := range s.Blockers {
		_, _ = fmt.Fprintf(w, "  cannot sleep (%s): %s\n", b.Code, b.Detail)
	}
}

func databasesSleepUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases sleep <name> [flags]         stop a database and mark it asleep, data is kept
  %[1]s databases wake <name> [flags]          start a sleeping database
  %[1]s databases sleep status <name> [flags]  show the sleep state and what blocks a sleep

Sleep is refused while running apps use the database, or while a backup,
restore, import or upgrade runs. A sleeping database accepts no connections.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the sleep state as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
