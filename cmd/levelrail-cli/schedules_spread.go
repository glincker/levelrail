package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSchedulesPressure implements "schedules pressure".
func runSchedulesPressure(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6769b0e28888
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "schedules pressure", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s schedules pressure    where schedules start in the same minute\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.SchedulePressure(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("schedules pressure: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		writeSchedulePressure(stdout, res)
	})
}

func writeSchedulePressure(w io.Writer, p apiclient.SchedulePressure) {
	if len(p.Spots) == 0 {
		_, _ = fmt.Fprintf(w, "no crowded minutes: fewer than %d of %d schedules start together\n", p.Threshold, p.Total)
	}
	for _, s := range p.Spots {
		_, _ = fmt.Fprintf(w, "%s %s  %d start together on %s: %s\n", s.Time, p.Timezone, s.Count, spreadServer(s.Server), strings.Join(s.IDs, ", "))
	}
	if p.Hidden > 0 {
		_, _ = fmt.Fprintf(w, "%d schedules you cannot see are not included\n", p.Hidden)
	}
	_, _ = fmt.Fprintln(w, "load is counted as the number of starts, not measured CPU or memory")
}

func spreadServer(name string) string {
	if name == "" {
		return "this server"
	}
	return name
}

// runSchedulesSpread implements "schedules spread": a preview unless --yes or --undo.
func runSchedulesSpread(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "schedules spread", "print the result as JSON to stdout and nothing else", stderr)
	window := fs.String("window", "", "server local time window for new times, such as 01:00-05:00")
	kinds := fs.String("kinds", "", "comma separated kinds to move: backup, task, restart, deploy, sql")
	only := fs.String("only", "", "comma separated ids to apply, including ones not selected by default")
	yes := fs.Bool("yes", false, "apply the proposed times")
	undoFile := fs.String("undo-file", "schedule-spread-undo.json", "where --yes saves the undo plan")
	undo := fs.String("undo", "", "restore the times saved in this undo file")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s schedules spread [--window 01:00-05:00] [--kinds backup,task] [--only ID,ID] [--yes] [--undo-file FILE]\n  %s schedules spread --undo schedule-spread-undo.json\n", prog, prog)
		fs.VisitAll(func(f *flag.Flag) { _, _ = fmt.Fprintf(stderr, "  --%s  %s\n", f.Name, f.Usage) })
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	// The apply route takes dry_run in its body, so the plan request is not turned into a client side dry run.
	dryRun := dryRunRequested
	dryRunRequested = false
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("schedules spread: %w", err))
	}

	var reqs []apiclient.SpreadApplyRequest
	if *undo != "" {
		raw, err := os.ReadFile(*undo)
		if err != nil {
			return fail(err)
		}
		if err := json.Unmarshal(raw, &reqs); err != nil {
			return fail(fmt.Errorf("read undo file: %w", err))
		}
	} else {
		plan, err := client.PlanScheduleSpread(ctx, apiclient.SpreadPlanRequest{Window: *window, Kinds: splitSpreadList(*kinds)})
		if err != nil {
			return fail(err)
		}
		if !*yes {
			return writeScheduledTaskResult(stdout, stderr, of, plan, func() { writeSpreadPlan(stdout, plan) })
		}
		reqs = spreadOneByOne(plan, splitSpreadList(*only))
	}

	save := ""
	if *undo == "" && !dryRun {
		save = *undoFile
	}
	res, err := applySpreadRows(ctx, client, reqs, dryRun, save)
	saved := save != "" && len(res.undo) > 0
	code := writeScheduledTaskResult(stdout, stderr, of, apiclient.SpreadApplyResult{Items: res.items}, func() {
		for _, it := range res.items {
			_, _ = fmt.Fprintf(stdout, "%-8s  %s  %s\n", it.Status, it.ID, it.Message)
		}
		if saved {
			_, _ = fmt.Fprintf(stdout, "take it back with: %s schedules spread --undo %s\n", prog, save)
		}
	})
	if err != nil {
		return fail(err)
	}
	for _, it := range res.items {
		if code == 0 && it.Status != apiclient.SpreadApplied && it.Status != apiclient.SpreadWouldApply {
			return 1
		}
	}
	return code
}

// spreadOneByOne splits an apply into one request per row, so each undo is in hand before the next change.
func spreadOneByOne(plan apiclient.SpreadPlan, only []string) []apiclient.SpreadApplyRequest {
	var out []apiclient.SpreadApplyRequest
	for _, r := range plan.Rows {
		picked := r.Selected
		if len(only) > 0 {
			picked = slices.Contains(only, r.ID)
		}
		if picked && r.NewCron != "" {
			out = append(out, apiclient.SpreadApplyRequest{Rows: plan.Rows, PlanHash: plan.PlanHash, Only: []string{r.ID}})
		}
	}
	return out
}

type spreadApplied struct {
	items []apiclient.SpreadOutcome
	undo  []apiclient.SpreadApplyRequest
}

// applySpreadRows sends the requests in turn and rewrites the undo file after every change.
func applySpreadRows(ctx context.Context, client *apiclient.Client, reqs []apiclient.SpreadApplyRequest, dryRun bool, undoFile string) (spreadApplied, error) {
	out := spreadApplied{items: []apiclient.SpreadOutcome{}}
	for _, req := range reqs {
		req.DryRun = dryRun
		res, err := client.ApplyScheduleSpread(ctx, req)
		if err != nil {
			return out, err
		}
		out.items = append(out.items, res.Items...)
		if res.Undo == nil || undoFile == "" {
			continue
		}
		out.undo = append(out.undo, *res.Undo)
		raw, err := json.MarshalIndent(out.undo, "", "  ")
		if err != nil {
			return out, fmt.Errorf("save undo file: %w", err)
		}
		if err := os.WriteFile(undoFile, raw, 0o600); err != nil {
			return out, fmt.Errorf("a time changed but the undo file was not saved, so nothing more was changed: %w", err)
		}
	}
	return out, nil
}

func splitSpreadList(v string) []string {
	return strings.FieldsFunc(v, func(c rune) bool { return c == ',' || c == ' ' })
}

func writeSpreadPlan(w io.Writer, plan apiclient.SpreadPlan) {
	writeSchedulePressure(w, plan.Pressure)
	moves := 0
	for _, r := range plan.Rows {
		if r.NewCron == "" {
			_, _ = fmt.Fprintf(w, "stays   %s  %q  (%s)\n", r.ID, r.OldCron, r.Reason)
			continue
		}
		moves++
		note := ""
		if len(r.Warnings) > 0 {
			note = "  check: " + strings.Join(r.Warnings, ", ")
		}
		if !r.Selected {
			note += "  (not applied unless named in --only)"
		}
		_, _ = fmt.Fprintf(w, "move    %s  %q -> %q %s%s\n", r.ID, r.OldCron, r.NewCron, r.Timezone, note)
	}
	if moves > 0 {
		_, _ = fmt.Fprintln(w, "preview only: add --yes to apply. Scheduled backups already run one after another, so spreading them mainly makes their times true")
	}
}
