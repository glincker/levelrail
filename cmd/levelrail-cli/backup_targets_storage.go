package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const storagePollInterval = 2 * time.Second

// storageReasons explains the codes the API gives for items it only lists or left alone.
var storageReasons = map[string]string{
	"no_record":           "no record on this server, list only",
	"second_copy":         "second copy of a backup, list only",
	"unfinished_upload":   "list only, a bucket rule that aborts unfinished uploads clears it",
	"too_new":             "too recent to remove",
	"not_listed":          "not found in the bucket",
	"in_use":              "a backup record points at it",
	"destination_unknown": "list only, no record of which bucket the delete was for; the server keeps retrying it",
	"destination_changed": "list only, the target was changed after the delete failed",
}

func storageReason(code string) string {
	// ref: 9d0cc20c3d1e
	if text, ok := storageReasons[code]; ok {
		return text
	}
	return code
}

// versioningNote says what a delete does on a bucket with versioning; empty when versions are not kept.
func versioningNote(versioning string) string {
	switch versioning {
	case "":
		return ""
	case "Suspended":
		return "versioning is suspended on this bucket, so a delete can be final and older versions may remain"
	}
	return "the bucket keeps old versions, so no space is freed until a bucket rule expires them"
}

func runStorageCheckAndWait(ctx context.Context, client *apiclient.Client, id string) (apiclient.StorageCheck, error) {
	check, err := client.StartStorageCheck(ctx, id)
	if err != nil {
		// A check made moments ago refuses a new one; its result is still good to show.
		last, gerr := client.GetStorageCheck(ctx, id)
		if gerr != nil || last.Report == nil {
			return apiclient.StorageCheck{}, fmt.Errorf("start storage check of %q: %w", id, err)
		}
		return last, nil
	}
	for check.State == "running" {
		time.Sleep(storagePollInterval)
		if check, err = client.GetStorageCheck(ctx, id); err != nil {
			return apiclient.StorageCheck{}, fmt.Errorf("read storage check of %q: %w", id, err)
		}
	}
	if check.State != "done" || check.Report == nil {
		return check, fmt.Errorf("storage check of %q failed: %s", id, check.Error)
	}
	return check, nil
}

func printMissingBackups(w io.Writer, rep *apiclient.StorageReport) {
	if !rep.MissingChecked {
		_, _ = fmt.Fprintln(w, "not checked for missing backups: the storage was not listed to the end")
		return
	}
	if len(rep.Missing) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "Missing backups (recorded as succeeded, file no longer in the storage, cannot be restored from here):")
	for _, m := range rep.Missing {
		_, _ = fmt.Fprintf(w, "  %-12s %-30s %10s  %s  %s\n", m.Kind, m.Resource, humanBytes(m.Bytes), m.StartedAt, m.Key)
	}
	if rep.MissingTruncated {
		_, _ = fmt.Fprintln(w, "  only the newest are shown")
	}
	_, _ = fmt.Fprintln(w, "next: take a new backup of each resource now, and verify it")
}

func printStorageItems(w io.Writer, items []apiclient.StorageItem) {
	for _, it := range items {
		note := storageReason(it.Reason)
		if it.Removable {
			note = "removable"
		}
		if it.Newer {
			note += ", newer than every record: import before judging it"
		}
		if it.Error != "" {
			note += ", delete fails: " + it.Error
		}
		_, _ = fmt.Fprintf(w, "  %-13s %10s  %s  %s (%s)\n", it.Class, humanBytes(it.Bytes), it.Modified, it.Key, note)
	}
}

// storageCostLine is empty without a price; reading the usage price needs an instance admin.
func storageCostLine(ctx context.Context, client *apiclient.Client, bytes int64, price float64) string {
	currency := ""
	if price <= 0 {
		u, err := client.GetUsageSettings(ctx)
		if err != nil {
			return ""
		}
		price, currency = u.Settings.StorageGiBMonth, u.Settings.Currency
	}
	if price <= 0 {
		return ""
	}
	return strings.TrimSpace(fmt.Sprintf("estimated cost: %.2f %s", float64(bytes)/(1<<30)*price, currency)) + " per month"
}

func runBackupTargetsStorage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets storage", "print the report as JSON", stderr)
	price := fs.Float64("price-gib-month", 0, "storage price per GiB per month for the cost line (default: the usage price, when readable)")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "backup-targets storage", "backup target id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	check, err := runStorageCheckAndWait(context.Background(), client, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := renderResult(stdout, of.Format, of.Query, check, func() {
		rep := check.Report
		_, _ = fmt.Fprintf(stdout, "%s: %d objects, %s, checked %s\n", check.TargetName, rep.Objects, humanBytes(rep.Bytes), rep.CheckedAt)
		if line := storageCostLine(context.Background(), client, rep.Bytes, *price); line != "" {
			_, _ = fmt.Fprintln(stdout, line)
		}
		if rep.Partial {
			_, _ = fmt.Fprintln(stdout, "partial: a limit was reached before everything was read")
		}
		for _, u := range rep.Usage {
			_, _ = fmt.Fprintf(stdout, "  %-22s %-30s %6d  %s\n", u.Kind, u.Resource, u.Objects, humanBytes(u.Bytes))
		}
		if rep.OldVersions > 0 {
			_, _ = fmt.Fprintf(stdout, "old versions: %d, %s, expired only by a bucket rule\n", rep.OldVersions, humanBytes(rep.OldBytes))
		}
		if len(rep.Unsupported) > 0 {
			_, _ = fmt.Fprintf(stdout, "not supported here: %s\n", strings.Join(rep.Unsupported, ", "))
		}
		printMissingBackups(stdout, rep)
		if len(rep.Items) > 0 {
			_, _ = fmt.Fprintln(stdout, "left behind:")
			printStorageItems(stdout, rep.Items)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runBackupTargetsClean(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets clean", "print the plan or the result as JSON", stderr)
	dryRun := fs.Bool("dry-run", false, "show what would be removed and change nothing (also the default without --yes)")
	yes := fs.Bool("yes", false, "repeat the failed deletes the plan lists")
	confirm := fs.String("confirm", "", "the target's name, required with --yes")
	limit := fs.Int("limit", 100, "most items in one run")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "backup-targets clean", "backup target id")
	if !ok {
		return exitUsage
	}
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	if *limit < 1 {
		return fail(newValidationError("--limit must be at least 1"))
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	check, err := client.GetStorageCheck(ctx, id)
	if err == nil && check.State != "done" {
		check, err = runStorageCheckAndWait(ctx, client, id)
	}
	if err != nil {
		return fail(err)
	}
	if check.Report == nil {
		return fail(errors.New("the storage check returned no report"))
	}
	ids := []string{}
	for _, it := range check.Report.Items {
		if it.Removable && len(ids) < *limit {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 {
		return render(stdout, stderr, of, apiclient.StorageCleanResult{DryRun: true, Items: []apiclient.StorageItem{}, Outcomes: []apiclient.StorageOutcome{}}, func() {
			_, _ = fmt.Fprintln(stdout, "nothing removable")
		})
	}
	plan, err := client.CleanStorageCheck(ctx, id, apiclient.StorageCleanRequest{Items: ids, DryRun: true})
	if err != nil {
		return fail(fmt.Errorf("plan cleanup of %q: %w", id, err))
	}
	if *dryRun || !*yes {
		return render(stdout, stderr, of, plan, func() {
			printStorageItems(stdout, plan.Items)
			if note := versioningNote(check.Report.Versioning); note != "" {
				_, _ = fmt.Fprintln(stdout, note)
			}
			_, _ = fmt.Fprintf(stdout, "preview only. Remove with --yes --confirm %q\n", check.TargetName)
		})
	}
	if *confirm != check.TargetName {
		return fail(newValidationError("add --confirm %q to delete", check.TargetName))
	}
	res, err := client.CleanStorageCheck(ctx, id, apiclient.StorageCleanRequest{Items: ids, PlanHash: plan.PlanHash, Confirm: *confirm})
	if err != nil {
		return fail(fmt.Errorf("clean %q: %w", id, err))
	}
	return render(stdout, stderr, of, res, func() {
		for _, o := range res.Outcomes {
			_, _ = fmt.Fprintf(stdout, "  %-8s %s %s\n", o.Status, o.Key, storageReason(o.Reason))
		}
		_, _ = fmt.Fprintf(stdout, "freed %s\n", humanBytes(res.FreedBytes))
	})
}

func render(stdout, stderr io.Writer, of outputFlags, data any, table func()) int {
	if err := renderResult(stdout, of.Format, of.Query, data, table); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runBackupTargetsRetentionPlan(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets retention-plan", "print the plan as JSON", stderr)
	keep := fs.Int("keep", 0, "newest backups to keep per resource (required, at least 1)")
	days := fs.Int("days", 0, "also remove backups older than this many days, even among the newest (0 is no age limit)")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "backup-targets retention-plan", "backup target id")
	if !ok {
		return exitUsage
	}
	if *keep < 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--keep must be at least 1"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	plan, err := client.PlanStorageRetention(context.Background(), id, *keep, *days)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plan retention for %q: %w", id, err))
	}
	return render(stdout, stderr, of, plan, func() {
		for _, r := range plan.Resources {
			_, _ = fmt.Fprintf(stdout, "  %-12s %-30s delete %4d  keep %4d  %s\n", r.Kind, r.Resource, r.Delete, r.Keep, humanBytes(r.FreedBytes))
			if n := r.Stays["restored"]; n > 0 {
				_, _ = fmt.Fprintf(stdout, "    %d kept because it was restored\n", n)
			}
			if n := r.Stays["referenced"]; n > 0 {
				_, _ = fmt.Fprintf(stdout, "    %d kept because a restore point, a deploy snapshot or an upgrade uses it\n", n)
			}
		}
		_, _ = fmt.Fprintf(stdout, "preview only: %d backups, %s. Change retention on each schedule to apply it. Backups without an active schedule are never removed.\n", plan.Delete, humanBytes(plan.FreedBytes))
		if note := versioningNote(plan.Versioning); note != "" {
			_, _ = fmt.Fprintln(stdout, note)
		}
	})
}
