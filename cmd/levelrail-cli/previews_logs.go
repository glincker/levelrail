package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
)

func appsPreviewsLogsUsage(prog string) string {
	// ref: fde5bd0ab0ee
	return fmt.Sprintf(`Usage:
  %[1]s apps previews logs <app-name> <pr-number> [--follow] [flags]

Prints the container logs of one pull request's preview. --follow streams new
lines until Ctrl+C. A preview is an app of its own, so for every search option
use "%[1]s apps logs" with the preview's app name.

Flags:
  --follow, -f        stream new log lines live
  --no-follow         stored entries even on a terminal
  --since string      how far back to read, e.g. "1h" (default: 1h)
  --tail, -n int      only show the last N entries
  --grep string       only lines matching this regular expression
  --level string      minimum level: trace, debug, info, warn, error or fatal
  --timestamps        with --follow, print the time of each line
  --json              print entries as a JSON array (JSON Lines with --follow)
`, prog)
}

// previewLogFlags are the "apps logs" flags this verb forwards.
type previewLogFlags struct {
	since, grep, level           string
	tail                         int
	follow, noFollow, timestamps bool
}

func (f previewLogFlags) args() []string {
	var out []string
	for _, kv := range [][2]string{{"--since", f.since}, {"--grep", f.grep}, {"--level", f.level}} {
		if kv[1] != "" {
			out = append(out, kv[0]+"="+kv[1])
		}
	}
	if f.tail != 0 {
		out = append(out, "--tail="+strconv.Itoa(f.tail))
	}
	if f.follow {
		out = append(out, "--follow")
	}
	if f.noFollow {
		out = append(out, "--no-follow")
	}
	if f.timestamps {
		out = append(out, "--timestamps")
	}
	return out
}

// runAppsPreviewsLogs finds the preview's own app, then hands over to "apps logs".
func runAppsPreviewsLogs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews logs", "print entries as a JSON array to stdout and nothing else", stderr)
	var lf previewLogFlags
	fs.StringVar(&lf.since, "since", "", "how far back to read, e.g. \"1h\"")
	fs.StringVar(&lf.grep, "grep", "", "only lines matching this regular expression")
	fs.StringVar(&lf.level, "level", "", "minimum level: trace, debug, info, warn, error or fatal")
	fs.IntVar(&lf.tail, "tail", 0, "only show the last N entries")
	fs.IntVar(&lf.tail, "n", 0, "shorthand for --tail")
	fs.BoolVar(&lf.follow, "follow", false, "stream new log lines live until Ctrl+C")
	fs.BoolVar(&lf.follow, "f", false, "shorthand for --follow")
	fs.BoolVar(&lf.noFollow, "no-follow", false, "print stored entries and exit even on a terminal")
	fs.BoolVar(&lf.timestamps, "timestamps", false, "with --follow, print the time of each line")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPreviewsLogsUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	positional := fs.Args()
	if len(positional) != 2 {
		_, _ = fmt.Fprint(stderr, appsPreviewsLogsUsage(prog))
		return exitUsage
	}
	app := positional[0]
	prNumber, err := strconv.Atoi(positional[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("pr number must be an integer"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	previews, err := client.ListPreviewEnvironments(context.Background(), app)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list previews for app %q: %w", app, err))
	}
	for _, p := range previews {
		if p.PRNumber != prNumber {
			continue
		}
		if p.PreviewAppID == "" {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview for app %q pr #%d has no app yet (status %s)", app, prNumber, p.Status))
		}
		forward := lf.args()
		for _, kv := range [][2]string{{"--token", tokenFlag}, {"--api-url", apiURLFlag}, {"--profile", profileFlag}, {"--output", string(of.Format)}, {"--query", of.Query}} {
			if kv[1] != "" {
				forward = append(forward, kv[0]+"="+kv[1])
			}
		}
		return runAppsLogs(prog, append(forward, p.PreviewAppID), stdout, stderr, lookupEnv)
	}
	return reportError(stdout, stderr, jsonOut, fmt.Errorf("no preview for app %q pr #%d", app, prNumber))
}
