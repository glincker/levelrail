package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runPrivateAccess implements "private-access status|check|revert": a look at a
// local Tailscale or WireGuard link and the public exposure, and the undo of a move.
func runPrivateAccess(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6f1c9aec4092
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, privateAccessUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, privateAccessUsage(prog))
		return exitOK
	case "status":
		return runPrivateAccessShow(prog, args[1:], stdout, stderr, lookupEnv, false)
	case "check":
		return runPrivateAccessShow(prog, args[1:], stdout, stderr, lookupEnv, true)
	case "revert":
		return runPrivateAccessRevert(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown private-access subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, privateAccessUsage(prog))
		return exitUsage
	}
}

func privateAccessUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s private-access status [flags]
  %[1]s private-access check [--baseline FINGERPRINT] [flags]
  %[1]s private-access revert [--app NAME ...] [flags]

status shows the detected Tailscale or WireGuard link, the dashboard and app URLs on it, and which apps can move to it.
check lists every port and route reachable from the internet and prints a fingerprint of that list. Pass it back as --baseline later to see whether anything new became public.
Neither of those changes anything.
revert puts apps back on the bind they had before they were moved to the private address. With no --app it reverts every app whose private address is gone.
`, prog)
}

func runPrivateAccessShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), check bool) int {
	name := "private-access status"
	if check {
		name = "private-access check"
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, name, "print the private access state as JSON to stdout and nothing else", stderr)
	var baseline string
	if check {
		fs.StringVar(&baseline, "baseline", "", "fingerprint from an earlier check, to see whether the public set changed")
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s [flags]\n\nFlags:\n", prog, name)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetPrivateAccess(context.Background(), baseline)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get private access: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if check {
			printPrivateAccessCheck(stdout, res)
			return
		}
		printPrivateAccess(stdout, prog, res)
	})
}

func printPrivateAccess(out io.Writer, prog string, r apiclient.PrivateAccessResource) {
	if !r.Detected {
		_, _ = fmt.Fprintln(out, "private link: none found (no single Tailscale or WireGuard interface), nothing is changed")
		_, _ = fmt.Fprintf(out, "next: %s tailscale connect --auth-key-stdin\n", prog)
		return
	}
	_, _ = fmt.Fprintf(out, "private link: %s on %s\n", r.Address, r.Selected)
	_, _ = fmt.Fprintf(out, "moving apps: %s\n", map[bool]string{true: "allowed", false: "off (privateaccess.enabled)"}[r.Enabled])
	if r.DashboardURL != "" {
		_, _ = fmt.Fprintf(out, "dashboard:   %s\n", r.DashboardURL)
	} else {
		_, _ = fmt.Fprintln(out, "dashboard:   not listening on this address")
	}
	for _, u := range r.URLs {
		_, _ = fmt.Fprintf(out, "app:         %-20s %s\n", u.App, u.URL)
	}
	for _, b := range r.Rebound {
		note := "bound to " + b.Address
		if b.Stale {
			note += " (address is gone, run private-access revert)"
		}
		_, _ = fmt.Fprintf(out, "moved app:   %-20s %s\n", b.App, note)
	}
	for _, a := range r.Apps {
		state := "can move to the private address"
		if !a.Eligible {
			state = "cannot move: " + a.Reason
		}
		_, _ = fmt.Fprintf(out, "public app:  %-20s %s\n", a.App, state)
	}
}

func printPrivateAccessCheck(out io.Writer, r apiclient.PrivateAccessResource) {
	_, _ = fmt.Fprintf(out, "public now:  %d ports and routes\n", len(r.Public))
	for _, e := range r.Public {
		_, _ = fmt.Fprintf(out, "  %-20s %-6s %s %s\n", e.App, e.Kind, e.Detail, e.Bind)
	}
	_, _ = fmt.Fprintf(out, "fingerprint: %s\n", r.PublicFingerprint)
	if r.Unchanged != nil {
		if *r.Unchanged {
			_, _ = fmt.Fprintln(out, "baseline:    same public set as before")
		} else {
			_, _ = fmt.Fprintln(out, "baseline:    the public set differs from the baseline")
		}
	}
}

type appNameList []string

func (l *appNameList) String() string     { return "" }
func (l *appNameList) Set(v string) error { *l = append(*l, v); return nil }

func runPrivateAccessRevert(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	name := "private-access revert"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, name, "print the result as JSON to stdout and nothing else", stderr)
	var apps appNameList
	fs.Var(&apps, "app", "app to put back on its previous bind (repeatable); default: every app whose private address is gone")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s [--app NAME ...] [flags]\n\nFlags:\n", prog, name)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	targets := []string(apps)
	if len(targets) == 0 {
		cur, err := client.GetPrivateAccess(context.Background(), "")
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get private access: %w", err))
		}
		for _, b := range cur.Rebound {
			if b.Stale {
				targets = append(targets, b.App)
			}
		}
		if len(targets) == 0 {
			_, _ = fmt.Fprintln(stdout, "nothing to revert: no moved app has lost its private address")
			return exitOK
		}
	}
	res, err := client.RevertPrivateAccess(context.Background(), targets)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("revert private access: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		for _, a := range res.Reverted {
			_, _ = fmt.Fprintf(stdout, "reverted:    %s\n", a)
		}
		for _, a := range res.Skipped {
			_, _ = fmt.Fprintf(stdout, "skipped:     %-20s %s\n", a.App, a.Reason)
		}
	})
}
