package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsReclaimLimit(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 35f2ed547328
	usage := fmt.Sprintf("Usage:\n  %[1]s apps reclaim-limit apply <app-name> [--margin-percent N] [flags]\n  %[1]s apps reclaim-limit revert <app-name> [flags]\n\nApply lowers an idle app's memory limit to its measured memory plus a margin.\nRevert restores the limit it replaced.\n", prog)
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, usage)
		return exitOK
	case "apply", "revert":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps reclaim-limit subcommand %q\n\n%s", prog, verb, usage)
		return exitUsage
	}
	label := "apps reclaim-limit " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	margin := -1
	if verb == "apply" {
		fs.IntVar(&margin, "margin-percent", -1, "headroom above the measured memory, 0 to 500 (server default when unset)")
	}
	setUsage(fs, stderr, usage+"\nFlags:\n")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var result apiclient.SqueezeLimit
	var err error
	if verb == "apply" {
		var m *int
		if margin != -1 {
			m = &margin
		}
		result, err = client.ApplySqueezeLimit(context.Background(), name, m)
	} else {
		result, err = client.RevertSqueezeLimit(context.Background(), name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s reclaim limit: %w", verb, err))
	}
	return writeResult(stdout, stderr, of, result, func() { printSqueezeLimit(stdout, result) })
}

func printSqueezeLimit(out io.Writer, l apiclient.SqueezeLimit) {
	show := func(b int64) string {
		if b == 0 {
			return "none"
		}
		return humanBytes(b)
	}
	when := "at the next deploy or restart"
	if l.AppliedLive {
		when = "now"
	}
	_, _ = fmt.Fprintf(out, "%s memory limit: %s -> %s (takes effect %s)\n", l.App, show(l.PreviousMemoryBytes), show(l.MemoryBytes), when)
}
