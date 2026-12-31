package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsRecentlyDeleted lists deleted apps and databases still inside the undo window, or restores one.
func runAppsRecentlyDeleted(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		w, code := stderr, exitUsage
		if len(args) > 0 {
			w, code = stdout, exitOK
		}
		_, _ = fmt.Fprint(w, appsRecentlyDeletedUsage(prog))
		return code
	}
	switch args[0] {
	case "list":
		return runAppsRecentlyDeletedList(prog, args[1:], stdout, stderr, lookupEnv)
	case "restore":
		return runAppsRecentlyDeletedRestore(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown apps recently-deleted subcommand %q\n\n%s", prog, args[0], appsRecentlyDeletedUsage(prog))
	return exitUsage
}

func appsRecentlyDeletedUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps recently-deleted list [flags]                      deleted apps and databases that can still be restored
  %[1]s apps recently-deleted restore <app|database> <name>     bring one back from its saved config
  %[1]s apps purge <name> --confirm <name>                      end the undo window now, erase the saved config and free the name

The undo window is the runtime setting retention.recently_deleted_days.
Secret values come back. The deploy source, deploy token, log drain, integrations and build hooks do not; restore prints the command to recreate each.
`, prog)
}

func runAppsRecentlyDeletedList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps recently-deleted list", "print the entries as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	rows, err := client.ListRecentlyDeleted(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list recently deleted: %w", err))
	}
	return writeResult(stdout, stderr, of, rows, func() {
		if len(rows) == 0 {
			_, _ = fmt.Fprintln(stdout, "nothing to restore")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "KIND\tNAME\tDELETED\tRESTORABLE UNTIL")
		for _, r := range rows {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Kind, r.Name, r.DeletedAt.Format("2006-01-02 15:04"), r.ExpiresAt.Format("2006-01-02 15:04"))
		}
		_ = tw.Flush()
	})
}

func runAppsRecentlyDeletedRestore(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps recently-deleted restore", "print the result as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, "apps recently-deleted restore", "<app|database> <name>", 2)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.RestoreRecentlyDeletedResult(context.Background(), pos[0], pos[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore %s %q: %w", pos[0], pos[1], err))
	}
	if res.ApprovalID != "" {
		return printRestoreParked(prog, pos[0], pos[1], res.ApprovalID, stdout, stderr, of)
	}
	return writeResult(stdout, stderr, of, res, func() {
		// Only apps come back stopped; a restored database is started by the server.
		state := ""
		if pos[0] == "app" {
			state = ", stopped; start it when ready"
		}
		_, _ = fmt.Fprintf(stdout, "restored %s %q%s\n", pos[0], pos[1], state)
		printRestoreAttention(stdout, res)
	})
}

// runAppsRestoreDeleted is the short form: apps restore <name>.
func runAppsRestoreDeleted(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps restore", "print the result as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, "apps restore", "<name>", 1)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.RestoreRecentlyDeletedResult(context.Background(), "app", pos[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore app %q: %w", pos[0], err))
	}
	if res.ApprovalID != "" {
		return printRestoreParked(prog, "app", pos[0], res.ApprovalID, stdout, stderr, of)
	}
	return writeResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "restored %q, stopped; start it when ready\n", pos[0])
		printRestoreAttention(stdout, res)
	})
}

// printRestoreParked reports a restore that waits for approval.
func printRestoreParked(prog, kind, name, approvalID string, stdout, stderr io.Writer, of outputFlags) int {
	payload := map[string]any{"restored": false, "pending_approval": approvalID}
	return parkedExit(writeResult(stdout, stderr, of, payload, func() {
		id := sanitizeServerText(approvalID)
		_, _ = fmt.Fprintf(stdout, "nothing restored yet: restoring %s %q waits for approval %s\napprove it with: %s deploy-approvals approve %s\n", kind, name, id, prog, id)
	}))
}

// printRestoreAttention lists what the restore could not bring back, with the command to recreate each.
func printRestoreAttention(w io.Writer, res apiclient.RestoreResult) {
	for _, a := range res.NeedsAttention {
		_, _ = fmt.Fprintf(w, "not restored: %s, recreate with: %s\n", strings.ReplaceAll(a.Category, "_", " "), a.Fix)
	}
}

// runAppsPurge is "apps purge <name> --confirm <name>": end a deleted app's undo window now.
func runAppsPurge(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps purge", "print {\"purged\": true} as JSON to stdout on success and nothing else", stderr)
	confirm := fs.String("confirm", "", "the app name again; the saved config, secrets and history are erased for good")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps purge", "app name")
	if !ok {
		return exitUsage
	}
	if *confirm != name {
		return reportError(stdout, stderr, jsonOut, newValidationError("apps purge needs --confirm %s: a purged app can no longer be restored", name))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.PurgeRecentlyDeleted(context.Background(), name, *confirm)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("purge app %q: %w", name, err))
	}
	if jsonOut {
		out := map[string]any{"purged": true}
		if len(res.DNSFailed) > 0 {
			out["dns_failed"] = res.DNSFailed
		}
		if len(res.KeptVolumes) > 0 {
			out["kept_volumes"] = res.KeptVolumes
		}
		_ = writeJSONLine(stdout, out)
		return exitOK
	}
	_, _ = fmt.Fprintf(stdout, "purged %q; its name is free again\n", name)
	if len(res.DNSFailed) > 0 {
		_, _ = fmt.Fprintf(stderr, "dns records were not removed for: %s\n", strings.Join(res.DNSFailed, ", "))
	}
	if len(res.KeptVolumes) > 0 {
		_, _ = fmt.Fprintf(stdout, "named data volumes left in place (purge never deletes data): %s\n", strings.Join(res.KeptVolumes, ", "))
		_, _ = fmt.Fprintln(stdout, "remove one you no longer need with: docker volume rm <name>")
	}
	return exitOK
}
