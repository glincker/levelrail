package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// runAppsAudit implements "apps audit".
func runAppsAudit(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 06c544d96479
	if len(args) > 0 && args[0] == "fix" {
		return runAppsAuditFix(prog, args[1:], stdout, stderr, lookupEnv)
	}
	label := "apps audit"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s apps audit [flags]\n  %[1]s apps audit fix memory [--names a,b] [--yes]\n\nLists host ports in use (conflicts marked) and the apps with no memory limit, no health check or a floating image tag.\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetFleetAudit(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		for _, p := range res.HostPorts {
			mark := ""
			if p.Conflict {
				mark = "  CONFLICT"
			}
			_, _ = fmt.Fprintf(stdout, "port %d/%s  %s%s\n", p.HostPort, p.Protocol, p.App, mark)
		}
		for _, l := range []struct {
			title string
			apps  []string
		}{{"no memory limit", res.NoMemoryLimit}, {"no health check", res.NoHealthCheck}, {"floating image tag", res.FloatingTag}, {"single replica", res.SingleReplica}} {
			if len(l.apps) > 0 {
				_, _ = fmt.Fprintf(stdout, "%s: %s\n", l.title, strings.Join(l.apps, ", "))
			}
		}
		if len(res.NoMemoryLimit) > 0 {
			_, _ = fmt.Fprintf(stdout, "\nsee a suggested memory limit per app: %s apps audit fix memory\n", prog)
		}
	})
}
