package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/kit/diskspace"
)

func settingsTelemetryUsage(prog string) string {
	// ref: 53a858cc0b0e
	return fmt.Sprintf(`Usage:
  %[1]s settings telemetry storage [flags]                   usage per source against the total telemetry disk budget
  %[1]s settings telemetry storage --preview [--budget-mb N]  what the budget would trim, deletes nothing
  %[1]s settings telemetry storage --reclaim                 run one trim pass now (root, enforcement must be on)

Change the budget with "%[1]s settings runtime set telemetry.disk_budget_mb N" and
telemetry.disk_budget_enforce.
`, prog)
}

func runSettingsTelemetry(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, settingsTelemetryUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, settingsTelemetryUsage(prog))
		return exitOK
	case "storage":
		return runSettingsTelemetryStorage(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown settings telemetry subcommand %q\n\n", prog, args[0])
	_, _ = fmt.Fprint(stderr, settingsTelemetryUsage(prog))
	return exitUsage
}

func runSettingsTelemetryStorage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "settings telemetry storage", "print the result as JSON to stdout and nothing else", stderr)
	preview := fs.Bool("preview", false, "list what the budget would trim, without deleting")
	reclaim := fs.Bool("reclaim", false, "run one trim pass now")
	budgetMB := fs.Int("budget-mb", 0, "preview: try this budget in MiB (-1 sizes from the disk, 0 off)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, settingsTelemetryUsage(prog)+"\nFlags:\n")
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	var try *int
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "budget-mb" {
			try = budgetMB
		}
	})
	if fs.NArg() != 0 || (*preview && *reclaim) || (try != nil && !*preview) {
		_, _ = fmt.Fprint(stderr, settingsTelemetryUsage(prog))
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	switch {
	case *preview:
		res, err := client.PreviewTelemetryStorage(ctx, try)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview telemetry storage: %w", err))
		}
		return finishRender(stdout, stderr, of, res, func() { printTelemetryPreview(stdout, res) })
	case *reclaim:
		res, err := client.ReclaimTelemetryStorage(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("reclaim telemetry storage: %w", err))
		}
		return finishRender(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintf(stdout, "%s before, %s after\n", diskspace.HumanBytes(res.BeforeBytes), diskspace.HumanBytes(res.AfterBytes))
			printTelemetryCuts(stdout, res.Deleted)
			if !res.Done {
				_, _ = fmt.Fprintln(stdout, "still over budget: run it again, or wait for the next sweep")
			}
		})
	}
	res, err := client.GetTelemetryStorage(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("telemetry storage: %w", err))
	}
	return finishRender(stdout, stderr, of, res, func() { printTelemetryStorage(stdout, res) })
}

func printTelemetryStorage(out io.Writer, s apiclient.TelemetryStorage) {
	budget := "off"
	if s.BudgetBytes > 0 {
		budget = diskspace.HumanBytes(s.BudgetBytes)
		if s.BudgetAuto {
			budget += " (from disk size)"
		}
	}
	mode := "warn only"
	if s.Enforce {
		mode = "enforced"
	}
	_, _ = fmt.Fprintf(out, "used %s, budget %s, %s\n", diskspace.HumanBytes(s.LiveBytes), budget, mode)
	if s.DaysUntilFull != nil {
		_, _ = fmt.Fprintf(out, "days until full: %.0f\n", *s.DaysUntilFull)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SOURCE\tSIZE\tROWS\tGROWTH PER DAY")
	for _, src := range s.Sources {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", src.Source, diskspace.HumanBytes(src.Bytes), src.Rows, diskspace.HumanBytes(src.GrowthBytesPerDay))
	}
	_ = tw.Flush()
}

func printTelemetryPreview(out io.Writer, p apiclient.TelemetryPreview) {
	if !p.OverBudget {
		_, _ = fmt.Fprintf(out, "%s used, within budget: nothing would be trimmed\n", diskspace.HumanBytes(p.LiveBytes))
		return
	}
	_, _ = fmt.Fprintf(out, "%s used, budget %s: about %s would be trimmed\n",
		diskspace.HumanBytes(p.LiveBytes), diskspace.HumanBytes(p.BudgetBytes), diskspace.HumanBytes(p.NeedBytes-p.UnmetBytes))
	printTelemetryCuts(out, p.Cuts)
	if p.UnmetBytes > 0 {
		_, _ = fmt.Fprintf(out, "%s cannot be trimmed without going below the per source floor\n", diskspace.HumanBytes(p.UnmetBytes))
	}
	if !p.Enforce {
		_, _ = fmt.Fprintln(out, "enforcement is off: nothing is deleted")
	}
}

func printTelemetryCuts(out io.Writer, cuts []apiclient.TelemetryCut) {
	if len(cuts) == 0 {
		return
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SOURCE\tROWS\tSIZE\tUP TO\tAPPS")
	for _, c := range cuts {
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\n", c.Source, c.Rows, diskspace.HumanBytes(c.Bytes), c.Until, strings.Join(c.Apps, ", "))
	}
	_ = tw.Flush()
}
