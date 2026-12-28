package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// runComposeExec is "apps exec" addressed as stack plus service, so the same access rules apply.
func runComposeExec(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0b2ac73202ba
	if len(args) < 2 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[1], "-") {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s compose exec <app> <service> [--json] [--timeout N] -- <command> [args...]\n  %[1]s compose exec <app> <service> --interactive [-- <shell>]\n", prog)
		return exitUsage
	}
	flags, command := args[2:], []string(nil)
	if i := slices.Index(flags, "--"); i >= 0 {
		flags, command = flags[:i], flags[i+1:]
	}
	forwarded := append(slices.Clone(flags), "--", args[0]+"-"+args[1])
	return runAppsExec(prog, append(forwarded, command...), stdout, stderr, lookupEnv)
}
