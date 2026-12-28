package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func hostActionsUsage(prog string) string {
	// ref: f1c3c23f6fca
	return fmt.Sprintf(`Usage:
  %[1]s host-actions status [flags]                                 what can be changed and what is pending
  %[1]s host-actions reboot [--delay N] [--confirm REBOOT]          restart this server
  %[1]s host-actions shutdown [--delay N] [--confirm SHUTDOWN]      turn this server off
  %[1]s host-actions cancel                                         drop a scheduled restart or shutdown
  %[1]s host-actions harden [--confirm HARDEN]                      turn off SSH password logins, undone unless confirmed
  %[1]s host-actions harden-confirm --confirm KEEP                  keep it, after a new SSH login worked
  %[1]s host-actions harden-rollback [--confirm REVERT]             undo it now; a change that was kept needs --confirm
  %[1]s host-actions docker [--live-restore on|off] [--nofile N] [--confirm APPLY]
  %[1]s host-actions docker-revert --confirm REVERT                 restore the previous Docker configuration

Without --confirm a change is only previewed. Real changes ask for your password.
All commands need a root token and accept --json.
`, prog)
}

// runHostActions implements "host-actions <verb>".
func runHostActions(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, hostActionsUsage(prog))
		return exitUsage
	}
	var path string
	switch args[0] {
	case "status":
	case "reboot":
		path = "power"
	case "shutdown":
		path = "power"
	case "cancel":
		path = "power/cancel"
	case "harden":
		path = "ssh"
	case "harden-confirm":
		path = "ssh/confirm"
	case "harden-rollback":
		path = "ssh/rollback"
	case "docker":
		path = "docker"
	case "docker-revert":
		path = "docker/revert"
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown host-actions command %q\n%s", prog, args[0], hostActionsUsage(prog))
		return exitUsage
	}
	verb := args[0]
	var confirm, liveRestore string
	var delay, nofile int
	var skipBackup bool
	setup := func(fs *flag.FlagSet) {
		switch verb {
		case "reboot", "shutdown":
			fs.IntVar(&delay, "delay", 1, "minutes to wait, so the action can still be cancelled")
			if verb == "reboot" {
				fs.BoolVar(&skipBackup, "skip-backup", false, "restart without the patch safety backups")
			}
		case "docker":
			fs.StringVar(&liveRestore, "live-restore", "", "on or off")
			fs.IntVar(&nofile, "nofile", 0, "default open file limit for new containers")
		}
		switch verb {
		case "reboot", "shutdown", "harden", "harden-confirm", "harden-rollback", "docker", "docker-revert":
			fs.StringVar(&confirm, "confirm", "", "type the word shown in the usage to make the change")
		}
	}
	return cloudCall(prog, "host-actions "+verb, args[1:], stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		ctx := context.Background()
		if len(pos) != 0 {
			return nil, nil, newValidationError("host-actions %s takes no arguments", verb)
		}
		if verb == "status" {
			st, err := c.GetHostActions(ctx)
			return st, func() { printHostActions(stdout, st) }, err
		}
		req := apiclient.HostActionRequest{Confirm: confirm, DelayMinutes: delay, Nofile: nofile, SkipBackup: skipBackup}
		switch verb {
		case "reboot", "shutdown":
			req.Action = verb
		case "docker":
			switch liveRestore {
			case "":
			case "on", "off":
				on := liveRestore == "on"
				req.LiveRestore = &on
			default:
				return nil, nil, newValidationError("--live-restore must be on or off")
			}
		}
		// These two only undo, so they never prompt unless the SSH change was already kept.
		if verb == "cancel" || (verb == "harden-rollback" && confirm == "") {
			res, err := c.PostHostAction(ctx, path, req)
			return res, func() { _, _ = fmt.Fprintln(stdout, "Done.") }, err
		}
		apply := confirm != ""
		if !apply && (verb == "harden-confirm" || verb == "docker-revert") {
			return nil, nil, newValidationError("host-actions %s needs --confirm", verb)
		}
		dry := true
		req.DryRun = &dry
		if apply && (verb == "harden" || verb == "docker") {
			plan, err := c.PostHostAction(ctx, path, req)
			if err != nil {
				return nil, nil, err
			}
			// Shown before the password prompt, and the server refuses if it no longer holds.
			printHostAction(stderr, plan)
			switch {
			case plan.SSH != nil:
				req.PlanHash = plan.SSH.PlanHash
			case plan.Docker != nil:
				req.PlanHash = plan.Docker.PlanHash
			}
		}
		dry = !apply
		var res apiclient.HostActionResult
		var err error
		if apply {
			res, err = withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.HostActionResult, error) {
				req.StepUp = p
				return c.PostHostAction(ctx, path, req)
			})
		} else {
			res, err = c.PostHostAction(ctx, path, req)
		}
		return res, func() { printHostAction(stdout, res) }, err
	})
}

func printHostActions(w io.Writer, st apiclient.HostActionsStatus) {
	if !st.Available {
		_, _ = fmt.Fprintf(w, "Server changes are not available: %s\n", st.Reason)
		return
	}
	if p := st.ScheduledPower; p != nil {
		_, _ = fmt.Fprintf(w, "Scheduled: %s at %s\n", p.Action, p.At.Format("2006-01-02 15:04 MST"))
	}
	_, _ = fmt.Fprintf(w, "SSH hardening applied: %s, waiting for confirmation: %s\n", strconv.FormatBool(st.SSH.Applied), strconv.FormatBool(st.SSH.Pending))
	_, _ = fmt.Fprintf(w, "Docker configuration can be reverted: %s\n", strconv.FormatBool(st.Docker.CanRevert))
}

func printHostAction(w io.Writer, res apiclient.HostActionResult) {
	if res.DryRun {
		_, _ = fmt.Fprintln(w, "Preview only, nothing was changed.")
	} else {
		_, _ = fmt.Fprintln(w, "Done.")
	}
	if p := res.Power; p != nil {
		_, _ = fmt.Fprintf(w, "%s\n", p.Command)
	}
	if s := res.SSH; s != nil {
		_, _ = fmt.Fprintf(w, "Settings: %s\nAccounts with a key: %s\n", strings.Join(s.Lines, ", "), strings.Join(s.KeyAccounts, ", "))
		if res.Applied {
			_, _ = fmt.Fprintf(w, "Log in from a new terminal, then run harden-confirm within %d seconds or it is undone.\n", s.ConfirmSeconds)
		}
	}
	if d := res.Docker; d != nil {
		_, _ = fmt.Fprintf(w, "Changed: %s\n%s", strings.Join(d.Changed, ", "), d.After)
		if d.RestartNeeded {
			_, _ = fmt.Fprintln(w, "The file limit takes effect after the next Docker restart.")
		}
	}
}
