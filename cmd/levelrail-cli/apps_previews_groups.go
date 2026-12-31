package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
)

func runAppsPreviewsGroups(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b0becb903c61
	usage := fmt.Sprintf(`Usage:
  %[1]s apps previews groups list [flags]
  %[1]s apps previews groups teardown <repo> <pr-number> [flags]

A group is every preview of one repository and pull request. <repo> is the
value "list" prints (host/owner/repo) or the repository URL.
`, prog)
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	sub := args[0]
	switch sub {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, usage)
		return exitOK
	case "list", "ls", "teardown":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps previews groups subcommand %q\n\n%s", prog, sub, usage)
		return exitUsage
	}

	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps previews groups "+sub, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if sub == "teardown" {
		number, err := strconv.Atoi(fs.Arg(1))
		if fs.NArg() != 2 || err != nil {
			_, _ = fmt.Fprint(stderr, usage)
			return exitUsage
		}
		result, err := client.TeardownPreviewGroup(context.Background(), fs.Arg(0), number)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("tear down preview group: %w", err))
		}
		code := writeResult(stdout, stderr, of, result, func() {
			_, _ = fmt.Fprintf(stdout, "removed %d preview(s)\n", len(result.Removed))
			for app, why := range result.Failed {
				_, _ = fmt.Fprintf(stdout, "%s: %s\n", app, why)
			}
		})
		return partialExit(code, len(result.Failed))
	}

	groups, err := client.ListPreviewGroups(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list preview groups: %w", err))
	}
	return writeResult(stdout, stderr, of, groups, func() {
		if len(groups) == 0 {
			_, _ = fmt.Fprintln(stdout, "no preview groups")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "REPO\tPR\tAPP\tSTATUS\tDOMAIN")
		for _, g := range groups {
			for _, p := range g.Previews {
				_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\n", g.Repo, g.PRNumber, p.AppName, p.Status, p.Domain)
			}
		}
		_ = tw.Flush()
	})
}
