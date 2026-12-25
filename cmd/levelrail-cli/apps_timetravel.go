package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// parseTravelTime accepts an RFC 3339 timestamp or a look-back such as 2h or 36h.
func parseTravelTime(v string, now time.Time) (time.Time, error) {
	// ref: 3b505c7bd09b
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	if d, err := time.ParseDuration(v); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("%q is not an RFC 3339 timestamp or a look-back like 2h", v)
}

// runAppsAt implements "apps at <name> --time T".
func runAppsAt(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps at", "print the state as JSON to stdout and nothing else", stderr)
	var when string
	fs.StringVar(&when, "time", "", "RFC 3339 timestamp or look-back such as 2h (required)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps at <name> --time <RFC3339|2h> [flags]\n\nShows the app as it was then: config revision, deployed image and commit,\nenv key names, domains, scale and health. Values of env and secrets are never shown.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps at", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	t, err := parseTravelTime(when, time.Now())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("--time: %v", err))
	}
	st, err := client.GetAppAt(context.Background(), name, t)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get state of app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, st, func() {
		_, _ = fmt.Fprintf(stdout, "%s at %s\n", name, t.Local().Format("2006-01-02 15:04:05"))
		_, _ = fmt.Fprintf(stdout, "  revision  %d (%s, %s)\n", st.Revision.N, st.Revision.Actor, st.Revision.At.Local().Format("2006-01-02 15:04:05"))
		if st.Deploy != nil {
			_, _ = fmt.Fprintf(stdout, "  deploy    %s %s\n", st.Deploy.Image, strings.TrimSpace(st.Deploy.CommitSHA))
		}
		_, _ = fmt.Fprintf(stdout, "  scale     %d\n  domains   %s\n  env keys  %s\n  secrets   %s\n", st.Replicas, strings.Join(st.Domains, ", "), strings.Join(st.EnvKeys, ", "), strings.Join(st.SecretRefs, ", "))
	})
}

// runAppsDiff implements "apps diff <name> --from T1 [--to T2]".
func runAppsDiff(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps diff", "print the diff as JSON to stdout and nothing else", stderr)
	var from, to string
	fs.StringVar(&from, "from", "", "start: RFC 3339 timestamp or look-back such as 24h (required)")
	fs.StringVar(&to, "to", "", "end: RFC 3339 timestamp or look-back (default: now)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps diff <name> --from <RFC3339|24h> [--to <RFC3339|1h>] [flags]\n\nShows what changed between two points in time. Secret values are never shown.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps diff", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	now := time.Now()
	t1, err := parseTravelTime(from, now)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("--from: %v", err))
	}
	var t2 time.Time
	if to != "" {
		if t2, err = parseTravelTime(to, now); err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("--to: %v", err))
		}
	}
	d, err := client.GetAppDiff(context.Background(), name, t1, t2)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("diff app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, d, func() {
		if len(d.Changes) == 0 {
			_, _ = fmt.Fprintf(stdout, "no differences between revision %d and %d\n", d.FromRevision, d.ToRevision)
			return
		}
		_, _ = fmt.Fprintf(stdout, "revision %d -> %d\n", d.FromRevision, d.ToRevision)
		printConfigDiff(stdout, d.Changes)
	})
}

// runAppsRevertTo implements "apps revert-to <name> --time T [--apply]".
func runAppsRevertTo(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps revert-to", "print the plan as JSON to stdout and nothing else", stderr)
	var when string
	var apply, restart bool
	fs.BoolVar(&restart, "restart", false, "with --apply, restart the app after reverting")
	fs.StringVar(&when, "time", "", "RFC 3339 timestamp or look-back such as 2h (required)")
	fs.BoolVar(&apply, "apply", false, "apply the revert (default: print the plan only)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps revert-to <name> --time <RFC3339|2h> [--apply [--restart]] [flags]\n\nPlans a return to the config in force at that time. Without --apply nothing changes.\nDatabase data, volumes and the image are not touched.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps revert-to", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	t, err := parseTravelTime(when, time.Now())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("--time: %v", err))
	}
	if restart && !apply {
		return reportError(stdout, stderr, jsonOut, newValidationError("--restart needs --apply: without it nothing changes"))
	}
	ctx := context.Background()
	res, err := client.RevertAppAt(ctx, name, t, !apply)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("revert app %q: %w", name, err))
	}
	out := revertOutput{RevertResult: res}
	msg, code := "", exitOK
	if restart && len(res.Changes) > 0 {
		msg, out.Applied, code = restartAfterWrite(ctx, client, prog, name, "", stderr)
	}
	if rc := writeScheduledTaskResult(stdout, stderr, of, out, func() {
		if len(res.Changes) == 0 {
			_, _ = fmt.Fprintf(stdout, "%s already matches revision %d\n", name, res.RevertedTo)
			return
		}
		verb := "plan: reverting"
		if apply {
			verb = "reverted"
		}
		_, _ = fmt.Fprintf(stdout, "%s %s to revision %d\n", verb, name, res.RevertedTo)
		printConfigDiff(stdout, res.Changes)
		if !apply {
			_, _ = fmt.Fprintln(stdout, "dry run, add --apply to make the change")
			return
		}
		printRevertFollowUp(ctx, stdout, client, prog, name, "--restart", msg, restart, out)
	}); rc != exitOK {
		return rc
	}
	return code
}
