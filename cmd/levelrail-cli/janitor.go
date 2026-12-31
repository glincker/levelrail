package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"math"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func janitorUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s janitor status [flags]                    disk state, policy, last pass and quarantined volumes
  %[1]s janitor run [--dry-run] [--if-needed]     one cleanup pass now (--dry-run previews, --if-needed waits for disk pressure)
  %[1]s janitor run --node <id> [--yes]           preview a remote node against its disk budget, --yes removes the safe classes
  %[1]s janitor policy [--enabled=BOOL ...]       show the policy, or change the fields you pass
  %[1]s janitor runs [--limit N]                  past cleanup passes, newest first

Policy flags: --enabled, --dry-run, --interval-minutes, --disk-free-budget-percent,
  --build-cache-budget-mb, --build-cache-max-age-hours, --volume-quarantine-days,
  --delete-orphan-volumes, --attempt-retention-days, --attempt-keep-per-app, --disabled-stages a,b
  --keep-image GLOB, --keep-volume GLOB (repeatable; replaces that list, "" clears it)
`, prog)
}

func runJanitor(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, janitorUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, janitorUsage(prog))
		return exitOK
	case "status":
		return runJanitorStatus(prog, args[1:], stdout, stderr, lookupEnv)
	case "run":
		return runJanitorRun(prog, args[1:], stdout, stderr, lookupEnv)
	case "policy":
		return runJanitorPolicy(prog, args[1:], stdout, stderr, lookupEnv)
	case "runs":
		return runJanitorRuns(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown janitor subcommand %q\n\n%s", prog, args[0], janitorUsage(prog))
	return exitUsage
}

func runJanitorStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "janitor status", "print the status as JSON to stdout and nothing else", stderr)
	// Only its own flags: the group usage lists policy flags this verb does not accept.
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s janitor status [flags]\n\nDisk state, policy, last pass and quarantined volumes.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	st, err := client.GetJanitor(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("janitor status: %w", err))
	}
	return writeResult(stdout, stderr, of, st, func() { printJanitorStatus(stdout, prog, st) })
}

func printJanitorStatus(out io.Writer, prog string, st apiclient.JanitorStatus) {
	mode := "removing"
	switch {
	case !st.Policy.Enabled:
		mode = "off"
	case st.Policy.DryRun:
		mode = "preview only"
	}
	_, _ = fmt.Fprintf(out, "cleanup: %s, every %d min\n", mode, st.Policy.IntervalMinutes)
	if st.AutoReclaimInactive != "" {
		_, _ = fmt.Fprintf(out, "warning: %s\nnext: %s janitor policy --enabled=true\n", st.AutoReclaimInactive, prog)
	}
	if st.TotalBytes > 0 {
		pressure := ""
		if st.Pressure {
			pressure = " (below the " + fmt.Sprintf("%.0f", st.Policy.DiskFreeBudgetPercent) + "% budget)"
		}
		_, _ = fmt.Fprintf(out, "disk: %s free of %s, %.1f%%%s\n", humanBytes(st.FreeBytes), humanBytes(st.TotalBytes), st.FreePercent, pressure)
	}
	_, _ = fmt.Fprintf(out, "reclaimed so far: %s\n", humanBytes(st.TotalReclaimed))
	if st.LastRun != nil {
		_, _ = fmt.Fprintf(out, "last pass: %s, %s, %s\n", st.LastRun.StartedAt.Format("2006-01-02 15:04"), st.LastRun.Trigger, humanBytes(st.LastRun.ReclaimedBytes))
	}
	if len(st.Policy.KeepImages) > 0 {
		_, _ = fmt.Fprintf(out, "keep images: %s\n", strings.Join(st.Policy.KeepImages, ", "))
	}
	if len(st.Policy.KeepVolumes) > 0 {
		_, _ = fmt.Fprintf(out, "keep volumes: %s\n", strings.Join(st.Policy.KeepVolumes, ", "))
	}
	if len(st.Quarantine) > 0 {
		tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "QUARANTINED VOLUME\tSIZE\tDELETABLE AT")
		for _, q := range st.Quarantine {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", q.Name, humanBytes(q.SizeBytes), q.DeletableAt.Format("2006-01-02"))
		}
		_ = tw.Flush()
	}
}

func runJanitorRun(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "janitor run", "print the report as JSON to stdout and nothing else", stderr)
	dry := fs.Bool("dry-run", false, "preview what would be removed without removing anything")
	ifNeeded := fs.Bool("if-needed", false, "run the size-driven stages only when free space is below the budget")
	node := fs.String("node", "", "run on a remote node instead: a preview with its disk budget, or a removal with --yes")
	yes := fs.Bool("yes", false, "with --node: remove the safe classes now instead of previewing")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, janitorUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if *node != "" {
		return runJanitorNode(client, *node, !*yes, jsonOut, of, stdout, stderr)
	}
	rep, err := client.RunJanitor(context.Background(), *dry, !*ifNeeded)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("janitor run: %w", err))
	}
	show := func() {
		printJanitorReport(stdout, rep)
		if rep.DryRun {
			// Advisory: a server without disk history just omits the line.
			if h, err := client.GetDiskHistory(context.Background(), janitorForecastDays); err == nil {
				printDaysBought(stdout, h, previewBytes(rep))
			}
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, rep, show); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if rep.Error != "" {
		return exitCheckFailed
	}
	return exitOK
}

// Same window and minimum basis as the dashboard forecast.
const (
	janitorForecastDays     = 30
	janitorForecastMinBasis = 7
)

// previewBytes counts what a dry run would remove, since it frees nothing itself.
func previewBytes(rep apiclient.JanitorReport) int64 {
	if rep.ReclaimedBytes > 0 {
		return rep.ReclaimedBytes
	}
	var sum int64
	for _, s := range rep.Stages {
		for _, it := range s.Items {
			if it.Action == "would_remove" {
				sum += it.SizeBytes
			}
		}
	}
	return sum
}

func printDaysBought(out io.Writer, h apiclient.DiskHistory, reclaimed int64) {
	f := h.Forecast
	if f.DaysUntilFull == nil || *f.DaysUntilFull <= 0 || f.BasisDays < janitorForecastMinBasis || len(h.Samples) == 0 {
		return
	}
	free := float64(h.Samples[len(h.Samples)-1].FreeBytes)
	if free <= 0 {
		return
	}
	if days := int(math.Round(float64(reclaimed) * *f.DaysUntilFull / free)); days >= 1 {
		_, _ = fmt.Fprintf(out, "at the current growth this buys about %d more days\n", days)
	}
}

func printJanitorReport(out io.Writer, rep apiclient.JanitorReport) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STAGE\tACTION\tITEM\tSIZE\tNOTE")
	for _, s := range rep.Stages {
		if s.Status == "skipped" {
			_, _ = fmt.Fprintf(tw, "%s\tskipped\t\t\t%s\n", s.Stage, s.Reason)
			continue
		}
		if len(s.Items) == 0 {
			_, _ = fmt.Fprintf(tw, "%s\tnothing to do\t\t\t\n", s.Stage)
		}
		for _, it := range s.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", s.Stage, strings.ReplaceAll(it.Action, "_", " "), it.Name, humanBytes(it.SizeBytes), it.Detail)
		}
		if s.Error != "" {
			_, _ = fmt.Fprintf(tw, "%s\tfailed\t\t\t%s\n", s.Stage, s.Error)
		}
	}
	_ = tw.Flush()
	candidates, removable := 0, 0
	for _, st := range rep.Stages {
		for _, it := range st.Items {
			switch it.Action {
			case "would_remove", "removed", "would_quarantine", "quarantined":
				candidates++
				removable++
			case "kept":
				candidates++
			}
		}
	}
	if candidates > 0 {
		_, _ = fmt.Fprintf(out, "%d candidates, %d removable (reasons for kept items are in the NOTE column)\n", candidates, removable)
	}
	if rep.DryRun {
		_, _ = fmt.Fprintln(out, "preview only, nothing was removed")
		return
	}
	_, _ = fmt.Fprintf(out, "freed %s\n", humanBytes(rep.ReclaimedBytes))
}

func runJanitorPolicy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "janitor policy", "print the policy as JSON to stdout and nothing else", stderr)
	enabled := fs.Bool("enabled", false, "turn scheduled cleanup on or off")
	dry := fs.Bool("dry-run", false, "scheduled passes preview without removing")
	interval := fs.Int("interval-minutes", 0, "minutes between scheduled passes")
	budget := fs.Float64("disk-free-budget-percent", 0, "free space percentage below which size-driven stages run")
	cacheMB := fs.Int64("build-cache-budget-mb", 0, "build cache size that triggers a deeper trim, 0 disables")
	cacheAge := fs.Int("build-cache-max-age-hours", 0, "idle build cache older than this is removed")
	quarantine := fs.Int("volume-quarantine-days", 0, "days an orphaned volume is held before it may be deleted")
	delVols := fs.Bool("delete-orphan-volumes", false, "let a pass delete volumes whose quarantine ended")
	retention := fs.Int("attempt-retention-days", 0, "age after which failed deploy attempts may be deleted")
	keep := fs.Int("attempt-keep-per-app", 0, "newest deploy attempts per app that are always kept")
	stages := fs.String("disabled-stages", "", "comma separated stages to skip (containers,images,build_cache,volumes,deploy_attempts), empty to enable all")
	var keepImages, keepVolumes repeatedFlag
	fs.Var(&keepImages, "keep-image", "image pattern a pass never removes (repeatable, \"\" clears)")
	fs.Var(&keepVolumes, "keep-volume", "volume pattern a pass never removes (repeatable, \"\" clears)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, janitorUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	var patch apiclient.JanitorPolicyPatch
	changed := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "enabled":
			patch.Enabled = enabled
		case "dry-run":
			patch.DryRun = dry
		case "interval-minutes":
			patch.IntervalMinutes = interval
		case "disk-free-budget-percent":
			patch.DiskFreeBudgetPercent = budget
		case "build-cache-budget-mb":
			patch.BuildCacheBudgetMB = cacheMB
		case "build-cache-max-age-hours":
			patch.BuildCacheMaxAgeHours = cacheAge
		case "volume-quarantine-days":
			patch.VolumeQuarantineDays = quarantine
		case "delete-orphan-volumes":
			patch.DeleteOrphanVolumes = delVols
		case "attempt-retention-days":
			patch.AttemptRetentionDays = retention
		case "attempt-keep-per-app":
			patch.AttemptKeepPerApp = keep
		case "disabled-stages":
			list := []string{}
			for _, s := range strings.Split(*stages, ",") {
				if s = strings.TrimSpace(s); s != "" {
					list = append(list, s)
				}
			}
			patch.DisabledStages = &list
		case "keep-image":
			patch.KeepImages = keepList(keepImages)
		case "keep-volume":
			patch.KeepVolumes = keepList(keepVolumes)
		default:
			return
		}
		changed = true
	})
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var (
		pol apiclient.JanitorPolicy
		err error
	)
	if changed {
		pol, err = client.UpdateJanitorPolicy(context.Background(), patch)
	} else {
		var st apiclient.JanitorStatus
		st, err = client.GetJanitor(context.Background())
		pol = st.Policy
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("janitor policy: %w", err))
	}
	return writeResult(stdout, stderr, of, pol, func() { printJanitorPolicy(stdout, pol) })
}

// keepList is the list to store; a lone empty value clears it.
func keepList(values []string) *[]string {
	list := []string{}
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			list = append(list, v)
		}
	}
	return &list
}

const defaultJanitorRunsLimit = 20

func runJanitorRuns(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "janitor runs", "print the runs as JSON to stdout and nothing else", stderr)
	limit := fs.Int("limit", defaultJanitorRunsLimit, "most runs to show")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, janitorUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if *limit < 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--limit must be at least 1"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	runs, err := client.ListJanitorRuns(context.Background(), *limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("janitor runs: %w", err))
	}
	return writeResult(stdout, stderr, of, runs, func() { printJanitorRuns(stdout, runs) })
}

func printJanitorRuns(out io.Writer, runs []apiclient.JanitorReport) {
	if len(runs) == 0 {
		_, _ = fmt.Fprintln(out, "no cleanup has run yet")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STARTED\tTRIGGER\tMODE\tFREED\tERROR")
	for _, r := range runs {
		mode := "removed"
		if r.DryRun {
			mode = "preview"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.StartedAt.Format("2006-01-02 15:04"), r.Trigger, mode, humanBytes(r.ReclaimedBytes), r.Error)
	}
	_ = tw.Flush()
}

func printJanitorPolicy(out io.Writer, p apiclient.JanitorPolicy) {
	_, _ = fmt.Fprintf(out, "enabled: %t\ndry-run: %t\ninterval-minutes: %d\ndisk-free-budget-percent: %.0f\n", p.Enabled, p.DryRun, p.IntervalMinutes, p.DiskFreeBudgetPercent)
	_, _ = fmt.Fprintf(out, "build-cache-budget-mb: %d\nbuild-cache-max-age-hours: %d\nvolume-quarantine-days: %d\ndelete-orphan-volumes: %t\n", p.BuildCacheBudgetMB, p.BuildCacheMaxAgeHours, p.VolumeQuarantineDays, p.DeleteOrphanVolumes)
	_, _ = fmt.Fprintf(out, "attempt-retention-days: %d\nattempt-keep-per-app: %d\ndisabled-stages: %s\n", p.AttemptRetentionDays, p.AttemptKeepPerApp, strings.Join(p.DisabledStages, ","))
	_, _ = fmt.Fprintf(out, "keep-images: %s\nkeep-volumes: %s\n", strings.Join(p.KeepImages, ","), strings.Join(p.KeepVolumes, ","))
}

func runJanitorNode(client *Client, id string, dry, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	res, err := client.CleanupNode(context.Background(), id, dry)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("janitor run node %q: %w", id, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		printNodeCleanup(stdout, res)
		if b := res.Budget; b != nil && b.BudgetBytes > 0 {
			_, _ = fmt.Fprintf(stdout, "unused images: %s against a %s budget", humanBytes(b.UnusedBytes), humanBytes(b.BudgetBytes))
			if b.OverBytes > 0 {
				_, _ = fmt.Fprintf(stdout, ", %s over. Oldest first:\n", humanBytes(b.OverBytes))
				for _, it := range b.Oldest {
					_, _ = fmt.Fprintf(stdout, "  %s  %s\n", humanBytes(it.SizeBytes), it.Name)
				}
			} else {
				_, _ = fmt.Fprintln(stdout, ", within budget")
			}
		}
	})
}
