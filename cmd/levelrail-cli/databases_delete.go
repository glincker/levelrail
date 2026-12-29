package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesDelete implements "databases delete <name>": DELETE
// /api/v1/databases/{name}.
func runDatabasesDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases delete", "print {\"deleted\": true} as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesDeleteUsage(prog)) }
	force := fs.Bool("force", false, "detach apps that still connect to this database, then delete")
	deleteData := fs.Bool("delete-data", false, "also destroy the data volumes (needs --confirm NAME)")
	confirm := fs.String("confirm", "", "the database name again, required with --delete-data")
	restart := fs.Bool("restart", false, "with --force, restart the detached apps one at a time")
	fs.Bool("yes", false, "accepted for consistency with other delete commands; delete never prompts")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "databases delete", "database name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if *deleteData && *confirm != name {
		return reportError(stdout, stderr, jsonOut, newValidationError("--delete-data needs --confirm %s: the data is destroyed and cannot be recovered", name))
	}
	var err error
	var detached apiclient.DatabaseDetach
	if *deleteData {
		detached, err = client.DeleteDatabaseAndDataDetaching(context.Background(), name, *force)
	} else {
		detached, err = client.DeleteDatabaseDetaching(context.Background(), name, *force)
	}
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		detached, err = client.DeleteExternalDatabaseDetaching(context.Background(), name, *force)
	}
	if detached.Failed != "" {
		_, _ = fmt.Fprintf(stderr, "warning: apps not detached: %s (check their environment settings)\n", detached.Failed)
	}
	if len(detached.Apps) > 0 {
		hint := " (restart or redeploy them to drop the old variables)"
		if *restart && err == nil {
			hint = ""
		}
		_, _ = fmt.Fprintf(stderr, "detached from apps: %s%s\n", strings.Join(detached.Apps, ", "), hint)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete database %q: %w", name, err))
	}

	code := writeResult(stdout, stderr, of, map[string]bool{"deleted": true}, func() {
		_, _ = fmt.Fprintf(stdout, "database %q deleted\n", name)
	})
	if code != exitOK || !*restart {
		return code
	}
	timeout := envDurationOr(lookupEnv, envRestartWaitTimeout, 10*time.Minute)
	return restartDetachedApps(context.Background(), client, prog, detached.Apps, timeout, stderr)
}

// restartDetachedApps tries every app even after one fails, and reports to stderr so --json output is unchanged.
func restartDetachedApps(ctx context.Context, client *Client, prog string, apps []string, timeout time.Duration, stderr io.Writer) int {
	if len(apps) == 0 {
		return exitOK
	}
	envs, err := protectedByEnvironment(ctx, client)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "no app was restarted, could not check which apps are protected: %v\n", err)
		return exitCodeForError(err)
	}
	apps = slices.Clone(apps)
	slices.Sort(apps)
	code := exitOK
	for _, app := range slices.Compact(apps) {
		r, appCode := restartOneInheritingApp(ctx, client, app, envs, timeout, stderr)
		_, _ = fmt.Fprintf(stderr, "%s: %s (%s)\n", r.App, strings.ReplaceAll(r.Status, "_", " "), r.Detail)
		if r.Status == sharedAppFailed || r.Status == sharedAppRefused {
			_, _ = fmt.Fprintf(stderr, "  retry with: %s apps restart %s --wait\n", prog, r.App)
		}
		if appCode != exitOK {
			code = appCode
		}
	}
	return code
}

func databasesDeleteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases delete <name> [flags]

Stops a managed database and removes it from the control plane. Its data
volume and any backups in storage are kept. For an external database only
the local record is removed; the remote database is never contacted. Refuses while apps still connect
to it unless --force is given, which detaches those apps and names them.

Flags:
  --force                   detach apps that still connect to this database, then delete
  --restart                 with --force, restart the detached apps one at a time (protected and stopped apps are skipped)
  --yes                     accepted for consistency; delete never prompts
  --delete-data             also destroy the data volumes (needs --confirm NAME); without it they are kept as orphaned data
  --confirm string          the database name again, required with --delete-data
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print {"deleted": true} as JSON to stdout on success, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
