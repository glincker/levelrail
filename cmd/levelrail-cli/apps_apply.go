package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// pendingChangeCount is how many individual changes are pending: one per
// key, or one for a change that carries none.
func pendingChangeCount(p apiclient.PendingChanges) int {
	n := 0
	for _, c := range p.Changes {
		n += max(len(c.Keys), 1)
	}
	return n
}

// describePendingChanges renders "env A, B; secret TOKEN; config port".
func describePendingChanges(p apiclient.PendingChanges) string {
	parts := make([]string, 0, len(p.Changes))
	for _, c := range p.Changes {
		keys := append([]string(nil), c.Keys...)
		sort.Strings(keys)
		parts = append(parts, strings.TrimSpace(c.Kind+" "+strings.Join(keys, ", ")))
	}
	return strings.Join(parts, "; ")
}

// With apply, restarts the app now; otherwise reports the pending changes.
// Returns a failure code only when apply was requested and did not happen.
func afterConfigWrite(ctx context.Context, client *Client, prog, name string, apply bool, out, errOut io.Writer) int {
	return afterConfigWriteReason(ctx, client, prog, name, apply, "", out, errOut)
}

// afterConfigWriteReason is afterConfigWrite with an audit reason for the restart.
func afterConfigWriteReason(ctx context.Context, client *Client, prog, name string, apply bool, reason string, out, errOut io.Writer) int {
	pending, err := client.GetPendingChanges(ctx, name)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "could not check pending changes for app %q: %v\n", name, err)
		if apply {
			return exitCodeForError(err)
		}
		return exitOK
	}
	if !pending.Pending {
		return exitOK
	}
	if apply {
		if _, err := client.ApplyPendingChangesFor(ctx, name, reason); err != nil {
			_, _ = fmt.Fprintf(errOut, "could not apply pending changes for app %q: %v\n", name, err)
			return exitCodeForError(err)
		}
		_, _ = fmt.Fprintf(out, "applying %d pending change(s) to app %q: restarting it (%s)\n", pendingChangeCount(pending), name, describePendingChanges(pending))
		return exitOK
	}
	_, _ = fmt.Fprintf(out, "%d changes pending (%s). Run: %s apps apply %s (or pass --apply)\n", pendingChangeCount(pending), describePendingChanges(pending), prog, name)
	return exitOK
}

// restartAfterWrite restarts the app because the user asked for it. An empty
// pending list is not proof that nothing changed (an app with no applied
// snapshot hides config changes), so it falls back to a plain restart. A
// stopped app is left alone: msg then says why and applied is false.
func restartAfterWrite(ctx context.Context, client *Client, prog, name, reason string, errOut io.Writer) (msg string, applied bool, code int) {
	pending, err := client.GetPendingChanges(ctx, name)
	if err == nil && pending.Pending {
		if _, err = client.ApplyPendingChangesFor(ctx, name, reason); err == nil {
			msg = fmt.Sprintf("applying %d pending change(s) to app %q: restarting it (%s)", pendingChangeCount(pending), name, describePendingChanges(pending))
		}
	} else if appStopped(ctx, client, name) {
		return fmt.Sprintf("app %q is stopped: the change applies when it next starts", name), false, exitOK
	} else if _, err = client.RestartApp(ctx, name); err == nil {
		msg = fmt.Sprintf("restarting app %q to apply the change", name)
	}
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "the change was saved, but app %q was not restarted: %v\nretry with: %s apps restart %s\n", name, err, prog, name)
		return "", false, exitCodeForError(err)
	}
	return msg, true, exitOK
}

// appStopped is false on a failed lookup so the restart still reports the real error.
func appStopped(ctx context.Context, client *Client, name string) bool {
	app, err := client.GetApp(ctx, name)
	return err == nil && app.Suspended
}

// applyCommand is the command that brings a saved change to the running app.
// "apps apply" does nothing when the server sees nothing pending, so it is not offered then.
func applyCommand(ctx context.Context, client *Client, prog, name string) string {
	if pending, err := client.GetPendingChanges(ctx, name); err == nil && !pending.Pending {
		if appStopped(ctx, client, name) {
			return prog + " apps start " + name
		}
		return prog + " apps restart " + name
	}
	return prog + " apps apply " + name
}

type appsApplyResult struct {
	App     string                    `json:"app"`
	Applied bool                      `json:"applied"`
	Changes []apiclient.PendingChange `json:"changes"`
}

// runAppsApply implements "apps apply <name>": restart the app so its
// pending env, secret and config changes take effect. --all does every waiting app.
func runAppsApply(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps apply", "print the result as JSON to stdout and nothing else", stderr)
	var all, dryRun, yes bool
	var timeout time.Duration
	fs.BoolVar(&all, "all", false, "apply every app with waiting changes, one at a time, and stop at the first that is not healthy")
	fs.BoolVar(&dryRun, "dry-run", false, "with --all, list what waits and change nothing")
	fs.BoolVar(&yes, "yes", false, "with --all, do not ask before restarting")
	fs.DurationVar(&timeout, "timeout", 0, "with --all, how long each app may take to become healthy (default "+envRestartWaitTimeout+", then 10m)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s apps apply <name> [flags]\n  %[1]s apps apply --all [--dry-run] [--yes] [--timeout D] [flags]\n\nRestarts the app so saved env, secret and config changes reach the running\ncontainer. Does nothing when nothing is pending.\n\nChanges to shared variables are not seen as pending, so --all does not find\nthem: use \"%[1]s shared-env set ... --apply\" for those. --all checks up to\n%[2]s (default %[3]d) apps at once while listing.\n\nFlags:\n", prog, envApplyAllConcurrency, defaultApplyAllConcurrency)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	usageError := func(msg string) int {
		_, _ = fmt.Fprintf(stderr, "%s: apps apply: %s\n\n", prog, msg)
		fs.Usage()
		return exitUsage
	}
	if all {
		if fs.NArg() > 0 {
			return usageError("--all takes no app name")
		}
		if timeout <= 0 {
			timeout = envDurationOr(lookupEnv, envRestartWaitTimeout, 10*time.Minute)
		}
		return applyAll{
			prog: prog, client: apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv),
			stdout: stdout, stderr: stderr, jsonOut: jsonOut, of: of,
			dryRun: dryRun, yes: yes, timeout: timeout,
			concurrency: max(envInt(lookupEnv, envApplyAllConcurrency, defaultApplyAllConcurrency), 1),
		}.run(context.Background())
	}
	if dryRun || yes || timeout != 0 {
		return usageError("--dry-run, --yes and --timeout need --all")
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps apply", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	pending, err := client.GetPendingChanges(ctx, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("check pending changes for app %q: %w", name, err))
	}
	result := appsApplyResult{App: name, Changes: pending.Changes}
	if pending.Pending {
		if _, err := client.ApplyPendingChanges(ctx, name); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("apply pending changes for app %q: %w", name, err))
		}
		result.Applied = true
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() {
		if !result.Applied {
			_, _ = fmt.Fprintf(stdout, "nothing pending for app %q: its saved env and config already match the running release. To force a fresh container anyway: %s apps restart %s\n", name, prog, name)
			return
		}
		_, _ = fmt.Fprintf(stdout, "applying %d pending change(s) to app %q: restarting it (%s)\nwatch the rollout: %s deploys wait %s\n", pendingChangeCount(pending), name, describePendingChanges(pending), prog, name)
	})
}
