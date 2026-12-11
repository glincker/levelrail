package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsVolumesUsage lists every app volume's latest usage, or one app's.
func runAppsVolumesUsage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 172a569c796d
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps volumes usage", "print volume usage as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps volumes usage [app] [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return exitUsage
	}
	rows, err := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv).VolumeUsage(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get volume usage: %w", err))
	}
	if app := fs.Arg(0); app != "" {
		rows = slices.DeleteFunc(rows, func(v apiclient.VolumeStatus) bool { return v.App != app })
	}
	return writeScheduledTaskResult(stdout, stderr, of, rows, func() { printVolumeUsage(stdout, rows) })
}

func printVolumeUsage(stdout io.Writer, rows []apiclient.VolumeStatus) {
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(stdout, "no app volumes")
		return
	}
	const gib = float64(1 << 30)
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "APP\tVOLUME\tSTATUS\tUSED\tPERCENT\tGROWTH/DAY\tFULL IN")
	for _, v := range rows {
		used, pct, growth, full := "-", "-", "-", "-"
		if v.UsedBytes != nil {
			used = fmt.Sprintf("%.2f GiB", float64(*v.UsedBytes)/gib)
		}
		if v.Percent != nil {
			pct = fmt.Sprintf("%.1f%%", *v.Percent)
		}
		if v.GrowthBytesPerDay > 0 {
			growth = fmt.Sprintf("%.2f GiB", v.GrowthBytesPerDay/gib)
		}
		if v.DaysUntilFull != nil {
			full = fmt.Sprintf("%.0f days", *v.DaysUntilFull)
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", v.App, v.Volume, v.Status, used, pct, growth, full)
	}
	_ = w.Flush()
}
