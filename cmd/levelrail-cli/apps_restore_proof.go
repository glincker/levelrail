package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const notMeasured = "not measured"

// runAppsRestoreProof implements "apps restore-proof <app>".
func runAppsRestoreProof(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 973bfe0fa482
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps restore-proof", "print the result as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps restore-proof <app-name> [flags]\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps restore-proof", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	proof, err := client.GetAppRestoreProofTiming(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore proof of app %q: %w", appName, err))
	}
	return writeResult(stdout, stderr, of, proof, func() {
		printRestoreProof(stdout, proof, time.Now())
	})
}

func printRestoreProof(out io.Writer, p apiclient.RestoreProofTiming, now time.Time) {
	if len(p.Resources) == 0 {
		_, _ = fmt.Fprintln(out, "no volume or database to restore")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RESOURCE\tSTATE\tRESTORE TIME\tTIMED\tDATA WINDOW")
	for _, r := range p.Resources {
		timed := "-"
		if at, err := time.Parse(time.RFC3339, r.RecoveryAt); err == nil {
			timed = humanAgo(at, now)
		}
		_, _ = fmt.Fprintf(tw, "%s %s\t%s\t%s\t%s\t%s\n", r.Kind, r.Name, r.State, recoveryText(r.RecoveryMS), timed, dataWindowText(r.DataWindowSeconds))
	}
	_ = tw.Flush()
	total := recoveryText(p.RecoveryMS)
	if p.RecoveryBasis == apiclient.RecoveryBasisSumOfSeparate {
		total += " (added up from separate restores, not one end to end run)"
	}
	_, _ = fmt.Fprintf(out, "app restore time: %s\n", total)
	_, _ = fmt.Fprintf(out, "app data window: %s\n", dataWindowText(p.DataWindowSeconds))
}

func recoveryText(ms int64) string {
	if ms <= 0 {
		return notMeasured
	}
	return (time.Duration(ms) * time.Millisecond).String()
}

func dataWindowText(seconds *int64) string {
	if seconds == nil {
		return notMeasured
	}
	return (time.Duration(*seconds) * time.Second).String()
}
