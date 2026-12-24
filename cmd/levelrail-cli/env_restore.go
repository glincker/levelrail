package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runEnvRestore implements "env restore <app> <revision> --confirm <app>". History is kept: the restore is a new revision.
func runEnvRestore(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "env restore", "print the result as JSON to stdout and nothing else", stderr)
	var confirm string
	var apply bool
	fs.BoolVar(&apply, "apply", false, "restart the app now so the restored variables take effect")
	fs.StringVar(&confirm, "confirm", "", "the app name again, required to restore")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, envRestoreUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 2 {
		_, _ = fmt.Fprintf(stderr, "%s: env restore takes an app name and a revision number\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	name := fs.Arg(0)
	rev, err := strconv.Atoi(fs.Arg(1))
	if err != nil || rev < 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("revision must be a positive number"))
	}
	if confirm != name {
		return reportError(stdout, stderr, jsonOut, newValidationError("restoring env replaces the app's variables: pass --confirm %s to proceed", name))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	res, err := client.RestoreEnvRevision(ctx, name, rev, confirm)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore env revision %d of app %q: %w", rev, name, err))
	}
	out := struct {
		apiclient.EnvRevisionRestore
		Applied bool `json:"applied"`
	}{EnvRevisionRestore: res}
	msg, code := "", exitOK
	if apply {
		msg, out.Applied, code = restartAfterWrite(ctx, client, prog, name, "", stderr)
	}
	if rc := writeScheduledTaskResult(stdout, stderr, of, out, func() {
		printEnvNameDiff(stdout, res.Added, res.Changed, res.Removed)
		_, _ = fmt.Fprintf(stdout, "restored revision %d of app %q as new revision %d\n", res.Restored, name, res.Revision)
		switch {
		case msg != "":
			_, _ = fmt.Fprintln(stdout, msg)
		case !apply:
			_, _ = fmt.Fprintf(stdout, "restart the app to apply: %s (or pass --apply)\n", applyCommand(ctx, client, prog, name))
		}
	}); rc != exitOK {
		return rc
	}
	return code
}

// printEnvNameDiff prints variable names only, never values.
func printEnvNameDiff(w io.Writer, added, changed, removed []string) {
	for _, k := range added {
		_, _ = fmt.Fprintf(w, "+ %s (added)\n", k)
	}
	for _, k := range changed {
		_, _ = fmt.Fprintf(w, "~ %s (changed)\n", k)
	}
	for _, k := range removed {
		_, _ = fmt.Fprintf(w, "- %s (removed)\n", k)
	}
}

func envRestoreUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s env restore <app> <revision> --confirm <app> [flags]

Puts an app's variables back to what an earlier revision held. The restore is
saved as a new revision, so history is never rewritten. Only variable names
are printed. The change reaches the running container at the next restart.

Flags:
  --confirm string   the app name again, required
  --apply            restart the app now
  --token string     API token
  --api-url string   control plane base URL
  --profile string   named credentials profile to read
  --json             print the result as JSON to stdout, nothing else
  --output string    output format: json, table, or text
  --query string     JMESPath expression to filter the result before printing
  -h, --help         show this help
`, prog)
}

// runEnvRevisions implements "env revisions <app>" and "env revisions diff <app> <from> <to>".
func runEnvRevisions(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "diff" {
		return runEnvRevisionsDiff(prog, args[1:], stdout, stderr, lookupEnv)
	}
	const label = "env revisions"
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, label, "print the revisions as JSON to stdout and nothing else", stderr)
	limit := fs.Int("limit", 0, "how many revisions to list (default: the server's)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s env revisions <app> [--limit N] [flags]\n  %[1]s env revisions diff <app> <from> <to> [flags]\n\nOnly variable names are shown. Pass a revision number to env restore.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, stderr, singleArgCmd{prog, label, "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	revs, err := client.ListEnvRevisions(context.Background(), name, *limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list env revisions of app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, revs, func() {
		if len(revs) == 0 {
			_, _ = fmt.Fprintln(stdout, "no revisions")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "REV\tAT\tACTOR\tVARIABLES")
		for _, r := range revs {
			_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%d\n", r.Rev, safeTerminalText(r.At), safeTerminalText(r.Actor), len(r.Names))
		}
		_ = tw.Flush()
	})
}

func runEnvRevisionsDiff(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "env revisions diff"
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, label, "print the diff as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <app> <from> <to> [flags]\n\nFlags:\n", prog, label)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 3 {
		_, _ = fmt.Fprintf(stderr, "%s: %s takes an app name and two revision numbers\n\n", prog, label)
		fs.Usage()
		return exitUsage
	}
	from, errFrom := strconv.Atoi(fs.Arg(1))
	to, errTo := strconv.Atoi(fs.Arg(2))
	if errFrom != nil || errTo != nil || from < 1 || to < 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("revisions must be positive numbers"))
	}
	name := fs.Arg(0)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	d, err := client.DiffEnvRevisions(context.Background(), name, from, to)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("diff env revisions of app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, d, func() {
		printEnvNameDiff(stdout, d.Added, d.Changed, d.Removed)
		if d.Unreadable {
			_, _ = fmt.Fprintln(stdout, "warning: one revision snapshot is missing or unreadable, so the name comparison is partial")
		}
		if d.ChangedHidden {
			_, _ = fmt.Fprintln(stdout, "changed values are not compared for API tokens")
		}
		if len(d.Added)+len(d.Changed)+len(d.Removed) == 0 && !d.Unreadable {
			_, _ = fmt.Fprintln(stdout, "no differences in variable names")
		}
	})
}
