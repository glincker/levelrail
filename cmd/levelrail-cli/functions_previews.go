package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

func functionsPreviewsUsage(prog string) string {
	// ref: 05716f6c3609
	return fmt.Sprintf(`Usage:
  %[1]s functions previews <name> [flags]

Lists the pull request previews of a function. A function connected to a git
source with previews on gets one per pull request, removed when it closes.
`, prog)
}

func runFunctionsPreviews(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "functions previews", "print the previews as a JSON array", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, functionsPreviewsUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "functions previews", "function name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	previews, err := client.ListFunctionPreviews(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("previews of function %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, previews, func() {
		if len(previews) == 0 {
			printNoPreviews(context.Background(), client, name, stdout)
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "PR\tSTATUS\tOWN KV\tURL")
		for _, p := range previews {
			_, _ = fmt.Fprintf(tw, "#%d\t%s\t%t\t%s\n", p.PRNumber, p.Status, p.OwnKV, p.URL)
		}
		_ = tw.Flush()
	})
}
