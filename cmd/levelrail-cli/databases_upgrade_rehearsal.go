package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesUpgradeRehearsal implements "databases upgrade-rehearsal <name>".
func runDatabasesUpgradeRehearsal(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 832c520939ce
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases upgrade-rehearsal", "print the rehearsal as JSON to stdout and nothing else", stderr)
	var version string
	var cancel bool
	fs.StringVar(&version, "version", "", "start a rehearsal of an upgrade to this version; without it, show the latest rehearsal")
	fs.BoolVar(&cancel, "cancel", false, "stop the running rehearsal and destroy its copy")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage: %s databases upgrade-rehearsal <name> [--version V | --cancel]\n\nRehearses a major upgrade on a throwaway copy restored from the newest backup. The database itself is not touched.\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "databases upgrade-rehearsal", "database name")
	if !ok {
		return exitUsage
	}
	if cancel && version != "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--cancel and --version cannot be used together"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if cancel {
		if err := client.CancelUpgradeRehearsal(ctx, name); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("cancel rehearsal of database %q: %w", name, err))
		}
		_, _ = fmt.Fprintf(stderr, "cancelling the rehearsal of database %q\n", name)
		return exitOK
	}
	var res apiclient.UpgradeRehearsal
	var err error
	if version != "" {
		res, err = client.StartUpgradeRehearsal(ctx, name, version)
	} else {
		res, err = client.GetUpgradeRehearsal(ctx, name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("upgrade rehearsal of database %q: %w", name, err))
	}
	code := writeResult(stdout, stderr, of, res, func() { printUpgradeRehearsal(stdout, res) })
	if code == exitOK && (res.Status == "failed" || res.Status == "refused") {
		return exitCheckFailed
	}
	return code
}

func printUpgradeRehearsal(out io.Writer, res apiclient.UpgradeRehearsal) {
	_, _ = fmt.Fprintf(out, "%s: database %q %s -> %s\n", res.Status, res.Database, res.FromVersion, res.ToVersion)
	for _, r := range res.Refusals {
		_, _ = fmt.Fprintf(out, "refused: %s\n", r.Reason)
	}
	if res.Error != "" {
		_, _ = fmt.Fprintf(out, "failed at %s: %s\n", res.FailedStep, res.Error)
	}
	if res.TotalDuration > 0 {
		_, _ = fmt.Fprintf(out, "restore %s, upgrade %s, total %s\n", res.RestoreDuration.Round(time.Second), res.UpgradeDuration.Round(time.Second), res.TotalDuration.Round(time.Second))
	}
	if res.CleanupError != "" {
		_, _ = fmt.Fprintf(out, "the copy %s may still exist: %s\n", res.CopyName, res.CleanupError)
	}
}
