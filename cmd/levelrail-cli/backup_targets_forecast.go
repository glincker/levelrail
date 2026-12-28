package main

import (
	"context"
	"fmt"
	"io"
)

func runBackupTargetsForecast(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 8ca2cbb31bd6
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets forecast", "print the forecast as JSON to stdout", stderr)
	var keep, capacity int
	fs.IntVar(&keep, "keep", 0, "preview keeping only the newest N backups of each resource")
	fs.IntVar(&capacity, "capacity-gb", 0, "size limit of the storage, to estimate when it fills")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s backup-targets forecast <id> [--keep N] [--capacity-gb N]\n\nGrowth and estimated monthly price of a backup target.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "backup-targets forecast", "backup target id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	f, err := client.ForecastBackupTarget(context.Background(), id, keep, capacity)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("forecast backup target %q: %w", id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, f, func() {
		_, _ = fmt.Fprintf(stdout, "now: %d bytes in %d backups, about $%.2f per month\n", f.Bytes, f.Objects, float64(f.MonthlyCents)/100)
		if len(f.Projections) == 0 {
			_, _ = fmt.Fprintf(stdout, "a forecast needs a week of samples, %d days so far\n", f.SampleDays)
		}
		for _, p := range f.Projections {
			_, _ = fmt.Fprintf(stdout, "in %d days: %d bytes, about $%.2f per month\n", p.Days, p.Bytes, float64(p.MonthlyCents)/100)
		}
		if f.DaysUntilFull != nil {
			_, _ = fmt.Fprintf(stdout, "full in about %d days\n", *f.DaysUntilFull)
		}
		if f.WhatIf != nil {
			_, _ = fmt.Fprintf(stdout, "keeping %d would delete %d backups and free %d bytes\n", f.WhatIf.Keep, f.WhatIf.Delete, f.WhatIf.FreedBytes)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
