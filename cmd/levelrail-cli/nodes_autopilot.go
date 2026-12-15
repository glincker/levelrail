package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func autopilotUsage(prog string) string {
	// ref: d4080efcf551
	return fmt.Sprintf(`Usage:
  %[1]s nodes autopilot status [flags]     settings, free space and the last real run
  %[1]s nodes autopilot enable [flags]     turn the disk cleanup autopilot on
  %[1]s nodes autopilot disable [flags]    turn it off (previews still work)
  %[1]s nodes autopilot run --dry-run      preview what it would remove within the cap
  %[1]s nodes autopilot run                run now (needs the autopilot enabled)

Only dangling images and idle build cache are ever removed. Named volumes, data directories and anything an app references are never touched.
Thresholds, cap, cooldown and digest interval are runtime settings (disk.autopilot_*).
`, prog)
}

func runNodesAutopilot(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, autopilotUsage(prog))
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, autopilotUsage(prog))
		return exitOK
	case "status", "enable", "disable", "run":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown autopilot subcommand %q\n\n%s", prog, sub, autopilotUsage(prog))
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes autopilot "+sub, "print the result as JSON to stdout and nothing else", stderr)
	dry := fs.Bool("dry-run", false, "preview what would be removed, remove nothing")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, autopilotUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	switch sub {
	case "enable", "disable":
		if err := client.SetDiskAutopilot(ctx, sub == "enable"); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("autopilot %s: %w", sub, err))
		}
		fallthrough
	case "status":
		st, err := client.GetDiskAutopilot(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("autopilot status: %w", err))
		}
		return renderAutopilot(stdout, stderr, of, st, func() { printAutopilotStatus(stdout, st) })
	}
	res, err := client.RunDiskAutopilot(ctx, *dry)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("autopilot run: %w", err))
	}
	return renderAutopilot(stdout, stderr, of, res, func() { printAutopilotResult(stdout, res) })
}

func renderAutopilot(stdout, stderr io.Writer, of outputFlags, v any, human func()) int {
	if err := renderResult(stdout, of.Format, of.Query, v, human); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printAutopilotStatus(out io.Writer, st apiclient.DiskAutopilotStatus) {
	state := "off (previews only)"
	if st.Settings.Enabled {
		state = "on"
	}
	_, _ = fmt.Fprintf(out, "Autopilot: %s\n", state)
	_, _ = fmt.Fprintf(out, "Acts below %.0f%% free (now %.0f%%), cap %s per run, cooldown %s\n",
		st.Settings.ThresholdFreePercent, st.FreePercent, humanBytes(st.Settings.MaxReclaimBytes), time.Duration(st.Settings.CooldownNS))
	if st.LastRun != nil {
		_, _ = fmt.Fprintf(out, "Last run: %s, freed %s\n", st.LastRun.Format(time.RFC3339), humanBytes(st.LastReclaimed))
	}
	if st.CooldownUntil != nil {
		_, _ = fmt.Fprintf(out, "Next run allowed after %s\n", st.CooldownUntil.Format(time.RFC3339))
	}
}

func printAutopilotResult(out io.Writer, r apiclient.DiskAutopilotResult) {
	_, _ = fmt.Fprintf(out, "Outcome: %s", r.Outcome)
	if r.Reason != "" {
		_, _ = fmt.Fprintf(out, " (%s)", r.Reason)
	}
	_, _ = fmt.Fprintln(out)
	for _, c := range r.Planned {
		verb := "would remove"
		if !r.DryRun && r.Outcome == "ran" {
			verb = "removed"
		}
		_, _ = fmt.Fprintf(out, "%s %d %s item(s), %s\n", verb, c.Count, c.Kind, humanBytes(c.Bytes))
	}
	for _, c := range r.Held {
		_, _ = fmt.Fprintf(out, "held %d %s item(s), %s: %s\n", c.Count, c.Kind, humanBytes(c.Bytes), c.Reason)
	}
	if r.Outcome == "ran" {
		_, _ = fmt.Fprintf(out, "Freed %s\n", humanBytes(r.ReclaimedBytes))
	}
}
