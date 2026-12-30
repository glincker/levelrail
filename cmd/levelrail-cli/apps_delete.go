package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsDelete implements "apps delete <name>": DELETE
// /api/v1/apps/{name}. A 202 means the app is deleted but its containers are
// still being removed in the background (retried until they are gone).
func runAppsDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps delete", "print {\"deleted\": true} as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsDeleteUsage(prog)) }
	deleteData := fs.Bool("delete-data", false, "also destroy the app's data volumes (needs --confirm NAME)")
	confirm := fs.String("confirm", "", "the app name again, required with --delete-data")
	removeDNS := fs.Bool("remove-dns", false, "also delete the DNS records Levelrail created for the app's domains")
	plan := fs.Bool("plan", false, "only show what the delete leaves behind and which apps still use this one")
	cleanup := fs.String("cleanup", "", "also remove what belongs to the app outside it: all, or a list of webhook,dns,alerts,status,monitors")
	yes := fs.Bool("yes", false, "skip the confirmation prompt (required without a terminal or with --no-input)")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "apps delete", "app name")
	if !ok {
		return exitUsage
	}

	cleanupKinds, cleanupDNS, err := parseCleanupFlag(*cleanup)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if *plan {
		if *deleteData || *removeDNS || *cleanup != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--plan only reads: leave out --delete-data, --remove-dns and --cleanup"))
		}
		return printRemovalPlan(prog, name, apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv), stdout, stderr, jsonOut, of)
	}

	// --delete-data already needs the typed name, which is the confirmation.
	if err := confirmAction(stdinSource, stderr, fmt.Sprintf("Delete app %s", name), *yes || (*deleteData && *confirm == name), "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if *deleteData && *confirm != name {
		return reportError(stdout, stderr, jsonOut, newValidationError("--delete-data needs --confirm %s: the data is destroyed and cannot be recovered", name))
	}
	res, err := client.DeleteAppCleaning(context.Background(), name, apiclient.DeleteAppOptions{DeleteData: *deleteData, RemoveDNS: *removeDNS || cleanupDNS, Cleanup: cleanupKinds})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete app %q: %w", name, err))
	}

	if res.ApprovalID != "" {
		return printDeleteParked(name, res.ApprovalID, stdout, stderr, of)
	}

	payload := map[string]any{"deleted": true}
	if len(res.Cleanup) > 0 {
		payload["cleanup"] = res.Cleanup
	}
	if len(res.WillNotRestore) > 0 {
		payload["will_not_restore"] = res.WillNotRestore
	}
	if len(res.VolumesKept) > 0 {
		payload["volumes_kept"] = res.VolumesKept
	}
	if res.Pending {
		payload["teardown_pending"] = true
		payload["error"] = res.Error
	}
	if err := renderResult(stdout, of.Format, of.Query, payload, func() {
		defer printRemovalResults(stdout, res.Cleanup)
		printVolumesKept(stdout, res.VolumesKept)
		if res.Pending {
			_, _ = fmt.Fprintf(stdout, "app %q deleted, but its containers are not removed yet (%s); teardown retries automatically\n", name, res.Error)
			return
		}
		_, _ = fmt.Fprintf(stdout, "app %q deleted, containers removed\n", name)
		if len(res.WillNotRestore) > 0 {
			_, _ = fmt.Fprintf(stdout, "an undo will not bring back: %s\n", strings.ReplaceAll(strings.Join(res.WillNotRestore, ", "), "_", " "))
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !*deleteData && !jsonOut && (of.Format == "" || of.Format == "table" || of.Format == "text") {
		_, _ = fmt.Fprint(stderr, deleteUndoHint(prog, name, client))
	}
	// The app is gone but the data asked to be destroyed is not.
	if *deleteData && len(res.VolumesKept) > 0 {
		return exitPartial
	}
	return cleanupExitCode(res.Cleanup)
}

// printVolumesKept lists the volumes a data delete was asked to destroy but could not.
func printVolumesKept(out io.Writer, vols []apiclient.KeptVolume) {
	for _, k := range vols {
		where := k.NodeName
		if where == "" {
			where = "the control plane server"
		}
		_, _ = fmt.Fprintf(out, "data NOT removed: volume %s on %s (%s)\n", sanitizeServerText(k.Name), sanitizeServerText(where), sanitizeServerText(k.Reason))
	}
}

// deleteUndoHint names the restore command and, when the recently-deleted list knows it, the undo deadline.
func deleteUndoHint(prog, name string, client *Client) string {
	hint := undoHint(prog, "apps", "restore", name)
	rows, err := client.ListRecentlyDeleted(context.Background())
	if err != nil {
		return hint
	}
	for _, r := range rows {
		if r.Kind == "app" && r.Name == name && !r.ExpiresAt.IsZero() {
			return strings.TrimSuffix(hint, "\n") + " (until " + r.ExpiresAt.Format("2006-01-02 15:04") + ")\n"
		}
	}
	return hint
}

func appsDeleteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps delete <name> [flags]

Removes an app and stops and removes its containers. If the node is
unreachable or a stop fails, the app is still deleted and teardown is
retried until it succeeds (the command then reports it as pending).

Flags:
  --delete-data             also destroy the app's data volumes (needs --confirm NAME); without it they are kept as orphaned data;
                            exit 9 when a volume could not be removed
  --confirm string          the app name again, required with --delete-data
  --remove-dns              also delete the DNS records Levelrail created for the app's domains (kept by default)
  --plan                    only show what the delete leaves behind (webhook, DNS, alert rules, status page, monitors) and which apps still use this one
  --cleanup string          also remove those: all, or a list of webhook,dns,alerts,status,monitors; only what is recorded as this app's is removed,
                            the rest is reported as kept; exit 9 when a removal failed or was not confirmed
  --yes                     skip the confirmation prompt (required without a terminal or with --no-input)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print {"deleted": true, "teardown_pending": bool} as JSON to stdout on success, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
