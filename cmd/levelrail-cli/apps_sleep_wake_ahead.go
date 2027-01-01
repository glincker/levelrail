package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsSleepWakeAhead(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4f0f2b43e728
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps sleep wake-ahead", "print the result as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps sleep wake-ahead <app-name> [flags]\n\nReports repeating visit times. It does not wake anything.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps sleep wake-ahead", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	a, err := client.GetWakeAhead(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wake ahead report for app %q: %w", appName, err))
	}
	return writeResult(stdout, stderr, of, a, func() {
		printWakeAhead(stdout, a)
	})
}

func printWakeAhead(out io.Writer, a apiclient.WakeAhead) {
	_, _ = fmt.Fprintf(out, "%s (%d of %d days needed, %d visits recorded, times in %s)\n", a.Message, a.RecordedDays, a.NeededDays, a.Visits, a.Timezone)
	printWakeAheadProof(out, "this app", a.Proof)
	printWakeAheadProof(out, "all apps", a.FleetProof)
	if len(a.Windows) == 0 {
		return
	}
	const layout = "Mon 2006-01-02 15:04"
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "REPEATS\tWOULD WAKE\tVISITS BETWEEN\tSEEN")
	for _, w := range a.Windows {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s and %s\t%d of %d\n", w.Repeat, w.WakeAt.Format(layout), w.Start.Format("15:04"), w.End.Format("15:04"), w.Hits, w.Periods)
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintln(out, "report only: nothing is woken")
}

func printWakeAheadProof(out io.Writer, scope string, p *apiclient.WakeAheadProof) {
	if p == nil {
		return
	}
	if p.Hits+p.Misses == 0 {
		_, _ = fmt.Fprintf(out, "early wakes, %s: not enough data\n", scope)
		return
	}
	saved := "not enough data"
	if p.WaitSavedMs != nil {
		saved = fmt.Sprintf("%s over %d timed wakes", time.Duration(*p.WaitSavedMs)*time.Millisecond, p.MeasuredHits)
	}
	_, _ = fmt.Fprintf(out, "early wakes, %s: %d hit, %d missed, %d cold starts avoided, wait saved: %s\n", scope, p.Hits, p.Misses, p.ColdStartsAvoided, saved)
}
