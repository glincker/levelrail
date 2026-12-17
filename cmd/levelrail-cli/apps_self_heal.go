package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsSelfHeal is "apps self-heal <name> [on|off|inherit]".
func runAppsSelfHeal(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 07982adb0b3e
	mode := ""
	rest := make([]string, 0, len(args))
	for _, a := range args {
		if mode == "" && (a == "on" || a == "off" || a == "inherit") && len(rest) > 0 {
			mode = a
			continue
		}
		rest = append(rest, a)
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps self-heal", "print the self-heal setting as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps self-heal <name> [on|off|inherit] [flags]\n\nShows or sets whether the app is repaired automatically. inherit follows the app spec, then the instance setting health.self_heal.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps self-heal", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	var res apiclient.AppSelfHealResource
	var err error
	if mode == "" {
		res, err = client.GetAppSelfHeal(context.Background(), name)
	} else {
		res, err = client.SetAppSelfHeal(context.Background(), name, mode)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("self-heal for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printSelfHeal(stdout, res) })
}

func printSelfHeal(w io.Writer, r apiclient.AppSelfHealResource) {
	state := "off"
	if r.Enabled {
		state = "on"
	}
	_, _ = fmt.Fprintf(w, "Self-heal: %s (from %s, override %s)\n", state, r.Source, r.Override)
}

// runAppsProbes is "apps probes <name>".
func runAppsProbes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps probes", "print the probe results as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps probes <name> [flags]\n\nLists recent liveness and startup probe results, oldest first.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps probes", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	res, err := client.ListAppProbes(context.Background(), name, 0)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("probes for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if len(res.Results) == 0 {
			_, _ = fmt.Fprintln(stdout, "No probe results recorded yet.")
			return
		}
		for _, p := range res.Results {
			_, _ = fmt.Fprintf(stdout, "%s  %-8s  %-7s  %5d ms  %s %s\n", p.At.Format(time.RFC3339), p.Kind, p.Outcome, p.LatencyMS, p.Target, p.Reason)
		}
	})
}
