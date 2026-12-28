package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// scheduleDeployAt creates a one-shot scheduled deploy instead of deploying now.
// Exactly one of image or ref is set; at is an RFC 3339 time or a duration like "in 2h".
func scheduleDeployAt(prog string, client *Client, name, at, image, ref, idemKey string, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	when, err := parseRunAt(at, time.Now())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("--at: %v", err))
	}
	ctx := apiclient.WithIdempotencyKey(context.Background(), idemKey)
	sd, err := client.CreateScheduledDeploy(ctx, name, apiclient.ScheduledDeployRequest{
		RunAt: when.UTC().Format(time.RFC3339), Image: image, Ref: ref,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("schedule deploy for %s: %w", name, err))
	}
	warnScheduledImage(stderr, sd)
	return writeResult(stdout, stderr, of, sd, func() {
		_, _ = fmt.Fprintf(stdout, "scheduled %s for %s at %s; cancel with \"%s apps schedule cancel %s %s\"\n",
			describeScheduledDeploy(sd), name, sd.RunAt.Local().Format("2006-01-02 15:04:05 MST"), prog, name, sd.ID)
	})
}

// warnScheduledImage goes to stderr so --json output stays clean.
func warnScheduledImage(stderr io.Writer, sd apiclient.ScheduledDeploy) {
	if sd.Warning != "" {
		_, _ = fmt.Fprintf(stderr, "warning: %s\n", sd.Warning)
	}
}

func describeScheduledDeploy(sd apiclient.ScheduledDeploy) string {
	switch sd.Kind {
	case "image":
		return "image " + sd.Image
	case "promote":
		if sd.SourceApp == "" {
			return "promotion of " + sd.Image
		}
		return "promotion of " + sd.Image + " from " + sd.SourceApp
	}
	return "git ref " + sd.Ref
}

// promoteRunAt turns a promote command's --at into run_at, or "" when the flag is not set.
// clash names a flag that only makes sense for a promotion that runs now.
func promoteRunAt(at, clash string) (string, error) {
	if at == "" {
		return "", nil
	}
	if clash != "" {
		return "", newValidationError("--at cannot be combined with %s: a scheduled promotion runs later and every check runs again then", clash)
	}
	when, err := parseRunAt(at, time.Now())
	if err != nil {
		return "", newValidationError("--at: %v", err)
	}
	return when.UTC().Format(time.RFC3339), nil
}

// flagInUse returns the first of names whose flag is on, for a usage error.
func flagInUse(on map[string]bool, names ...string) string {
	for _, n := range names {
		if on[n] {
			return n
		}
	}
	return ""
}

func runAppsScheduleList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps schedule list", "print the scheduled deploys as JSON to stdout and nothing else", stderr)
	var status string
	fs.StringVar(&status, "status", "", "only these statuses, comma separated (pending, fired, missed, skipped_freeze, canceled, failed, pending_approval)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps schedule list <app> [flags]\n\nLists <app>'s one-shot scheduled deploys.\n\nFlags:\n  --status string  only these statuses, comma separated\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps schedule list", "an app name", 1)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	rows, err := client.ListScheduledDeploys(context.Background(), rest[0], status)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list scheduled deploys for %s: %w", rest[0], err))
	}
	return writeResult(stdout, stderr, of, rows, func() {
		if len(rows) == 0 {
			_, _ = fmt.Fprintf(stdout, "no scheduled deploys for %s\n", rest[0])
			return
		}
		for _, r := range rows {
			line := fmt.Sprintf("%s  %-16s  %s  %s", r.ID, r.Status, r.RunAt.Local().Format("2006-01-02 15:04:05"), describeScheduledDeploy(r))
			if r.Reason != "" {
				line += "  (" + r.Reason + ")"
			}
			_, _ = fmt.Fprintln(stdout, line)
		}
	})
}

func runAppsScheduleEdit(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps schedule edit", "print the updated scheduled deploy as JSON to stdout and nothing else", stderr)
	var at, image, ref string
	fs.StringVar(&at, "at", "", "new time, an RFC 3339 timestamp or a relative duration such as 2h")
	fs.StringVar(&image, "image", "", "deploy this image instead")
	fs.StringVar(&ref, "ref", "", "deploy this git ref instead")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps schedule edit <app> <id> [--at WHEN] [--image REF | --ref NAME] [flags]\n\nChanges a pending one-shot scheduled deploy. Omitted values are kept; you become\nthe requester it runs as. Where deploys need two-person approval only the\nrequester can edit, and only the time: otherwise cancel and schedule again.\n\nFlags:\n  --at string     new time (RFC 3339 or a duration such as 2h)\n  --image string  deploy this image instead\n  --ref string    deploy this git ref instead\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps schedule edit", "an app name and a scheduled deploy id", 2)
	if !ok {
		return exitUsage
	}
	switch {
	case at == "" && image == "" && ref == "":
		return reportError(stdout, stderr, jsonOut, newValidationError("set at least one of --at, --image or --ref"))
	case image != "" && ref != "":
		return reportError(stdout, stderr, jsonOut, newValidationError("set --image or --ref, not both"))
	}
	req := apiclient.ScheduledDeployUpdate{Image: image, Ref: ref}
	if at != "" {
		when, err := parseRunAt(at, time.Now())
		if err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("--at: %v", err))
		}
		req.RunAt = when.UTC().Format(time.RFC3339)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	cur, err := client.GetScheduledDeploy(context.Background(), rest[0], rest[1])
	var apiErr *apiclient.APIError
	switch {
	case err == nil && !cur.UpdatedAt.IsZero():
		req.UpdatedAt = &cur.UpdatedAt
	case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden:
		// A token that can deploy but not read still edits, without the version check.
	case err != nil:
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read scheduled deploy %s: %w", rest[1], err))
	}
	sd, err := client.UpdateScheduledDeploy(context.Background(), rest[0], rest[1], req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("edit scheduled deploy %s: %w", rest[1], err))
	}
	warnScheduledImage(stderr, sd)
	return writeResult(stdout, stderr, of, sd, func() {
		_, _ = fmt.Fprintf(stdout, "updated %s: %s for %s at %s; cancel with \"%s apps schedule cancel %s %s\"\n",
			sd.ID, describeScheduledDeploy(sd), rest[0], sd.RunAt.Local().Format("2006-01-02 15:04:05 MST"), prog, rest[0], sd.ID)
	})
}

func runAppsScheduleCancel(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps schedule cancel", "print the canceled scheduled deploy as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps schedule cancel <app> <id> [flags]\n\nCancels a pending one-shot scheduled deploy.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps schedule cancel", "an app name and a scheduled deploy id", 2)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	sd, err := client.CancelScheduledDeploy(context.Background(), rest[0], rest[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("cancel scheduled deploy %s: %w", rest[1], err))
	}
	return writeResult(stdout, stderr, of, sd, func() {
		_, _ = fmt.Fprintf(stdout, "canceled scheduled deploy %s for %s\n", sd.ID, rest[0])
	})
}
