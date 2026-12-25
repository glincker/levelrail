package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const cleanupKindDNS = "dns"

// cleanupKindNames is every value of --cleanup with the words the output uses for it.
var cleanupKindNames = []struct{ kind, label string }{
	{"webhook", "repository webhook"},
	{cleanupKindDNS, "DNS record"},
	{"alerts", "alert rule"},
	{"status", "status page entry"},
	{"monitors", "uptime monitor"},
}

func cleanupLabel(kind string) string {
	// ref: f121cf00a9a0
	for _, k := range cleanupKindNames {
		if k.kind == kind {
			return k.label
		}
	}
	return sanitizeServerText(kind)
}

// parseCleanupFlag splits --cleanup into the server's cleanup list and the DNS option, which is a parameter of its own.
func parseCleanupFlag(raw string) (kinds []string, dns bool, err error) {
	if raw == "" {
		return nil, false, nil
	}
	var known, chosen []string
	for _, k := range cleanupKindNames {
		known = append(known, k.kind)
	}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		switch {
		case part == "all":
			chosen = append(chosen, known...)
		case slices.Contains(known, part):
			chosen = append(chosen, part)
		default:
			return nil, false, newValidationError("--cleanup must be all or a list of %s, got %q", strings.Join(known, ","), part)
		}
	}
	for _, k := range known {
		switch {
		case !slices.Contains(chosen, k):
		case k == cleanupKindDNS:
			dns = true
		default:
			kinds = append(kinds, k)
		}
	}
	return kinds, dns, nil
}

func printRemovalPlan(prog, name string, client *Client, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	plan, err := client.GetAppRemovalPlan(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("removal plan of app %q: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, plan, func() { writeRemovalPlan(stdout, prog, name, plan) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func writeRemovalPlan(out io.Writer, prog, name string, plan apiclient.AppRemovalPlan) {
	var removable []string
	_, _ = fmt.Fprintf(out, "Outside app %q:\n", name)
	listed := false
	for _, g := range plan.Groups {
		if g.Reason != "" {
			listed = true
			_, _ = fmt.Fprintf(out, "  %s: not listed, %s\n", cleanupLabel(g.Kind), sanitizeServerText(g.Message))
		}
		can := false
		for _, item := range g.Items {
			listed = true
			state := "can be removed"
			if g.AfterUndo {
				state = "can be removed, once the undo window ends"
			}
			if !item.Removable {
				state = "stays: " + sanitizeServerText(item.Message)
			}
			can = can || item.Removable
			_, _ = fmt.Fprintf(out, "  %s %s%s (%s)\n", cleanupLabel(g.Kind), sanitizeServerText(item.Name), planDetail(item.Detail), state)
		}
		if can {
			removable = append(removable, g.Kind)
		}
	}
	if !listed {
		_, _ = fmt.Fprintln(out, "  nothing")
	}
	_, _ = fmt.Fprintln(out, "Still used by:")
	for _, ref := range plan.UsedBy {
		_, _ = fmt.Fprintf(out, "  %s: %s%s\n", sanitizeServerText(ref.App), strings.ReplaceAll(sanitizeServerText(ref.Kind), "_", " "), planDetail(ref.Detail))
	}
	if plan.UsedByHidden > 0 {
		_, _ = fmt.Fprintf(out, "  %d more app(s) you may not see\n", plan.UsedByHidden)
	}
	if len(plan.UsedBy) == 0 && plan.UsedByHidden == 0 {
		_, _ = fmt.Fprintln(out, "  no app found")
	}
	if plan.UsedByIncomplete {
		_, _ = fmt.Fprintln(out, "  this list is incomplete, a part could not be read")
	}
	if plan.Note != "" {
		_, _ = fmt.Fprintf(out, "%s\n", sanitizeServerText(plan.Note))
	}
	if len(removable) > 0 {
		_, _ = fmt.Fprintf(out, "Remove them with the app: %s apps delete %s --cleanup %s\n", prog, name, strings.Join(removable, ","))
	}
}

func planDetail(detail string) string {
	if detail == "" {
		return ""
	}
	return " [" + sanitizeServerText(detail) + "]"
}

func printRemovalResults(out io.Writer, results []apiclient.RemovalResult) {
	for _, r := range results {
		line := cleanupLabel(r.Kind)
		if r.Name != "" {
			line += " " + sanitizeServerText(r.Name)
		}
		switch r.State {
		case "removed":
			line += ": removed"
		case "scheduled":
			line += ": scheduled, " + sanitizeServerText(r.Message)
		case "unclear":
			line += ": NOT CONFIRMED, " + sanitizeServerText(r.Message)
		default:
			line += ": kept, " + sanitizeServerText(r.Message)
		}
		_, _ = fmt.Fprintln(out, line)
	}
}

// cleanupExitCode is exitPartial when a removal failed or was not confirmed; something kept on purpose is a success.
func cleanupExitCode(results []apiclient.RemovalResult) int {
	for _, r := range results {
		if r.State == "unclear" || r.Reason == "failed" || r.Reason == "unreadable" {
			return exitPartial
		}
	}
	return exitOK
}

func printDeleteParked(name, approvalID string, stdout, stderr io.Writer, of outputFlags) int {
	payload := map[string]any{"deleted": false, "pending_approval": approvalID}
	if err := renderResult(stdout, of.Format, of.Query, payload, func() {
		_, _ = fmt.Fprintf(stdout, "nothing deleted yet: deleting app %q waits for approval %s\n", name, sanitizeServerText(approvalID))
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
