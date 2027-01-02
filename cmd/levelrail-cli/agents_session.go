package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func agentsSessionUsage(prog string) string {
	// ref: 39f8dfc5b342
	return fmt.Sprintf(`  %[1]s agents session <id> [--limit N] [--json]

session lists what an agent changed, grouped into sittings, newest first, and what reversing
each change would take: exact, restore point or none. It then prints the commands in the order
to run them and why the other changes are left alone. It changes nothing.
`, prog)
}

func runAgentsSession(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "agents session", "print the plan as JSON to stdout and nothing else", stderr)
	limit := fs.Int("limit", 0, "most timeline entries to read (default: server default)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, agentsSessionUsage(prog)) }
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, ferr := resolveOutputFormat(*jsonOutP, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	if fs.NArg() != 1 {
		return usageError(stderr, prog, "agents session requires an agent id")
	}
	client := apiClientFromFlags(prog, *apiURLFlagP, *tokenFlagP, *profileFlagP, lookupEnv)
	plan, err := client.GetAgentSessionPlan(context.Background(), fs.Arg(0), *limit)
	if err != nil {
		return reportError(stdout, stderr, *jsonOutP, fmt.Errorf("agents session: %w", err))
	}
	return writeResult(stdout, stderr, outputFlags{format, *queryFlagP}, plan, func() {
		if len(plan.Sessions) == 0 {
			_, _ = fmt.Fprintln(stdout, "no changes")
			return
		}
		_, _ = fmt.Fprintf(stdout, "Grouping is %s.\n", plan.Grouping)
		for _, s := range plan.Sessions {
			_, _ = fmt.Fprintf(stdout, "\n%s to %s\n", s.StartedAt, s.EndedAt)
			for _, step := range s.Steps {
				_, _ = fmt.Fprintf(stdout, "  %s %s  [%s]\n", step.Method, step.Path, step.Reversal)
			}
			printUndoOrder(stdout, prog, s)
		}
		if plan.Truncated {
			_, _ = fmt.Fprintln(stdout, "\nolder entries were not read: raise --limit")
		}
	})
}

func printUndoOrder(w io.Writer, prog string, s apiclient.AgentSitting) {
	known := func(i int) bool { return i >= 0 && i < len(s.Steps) }
	if len(s.Order) > 0 {
		_, _ = fmt.Fprintln(w, "  undo order:")
	}
	for n, a := range s.Order {
		if !known(a.Step) {
			continue
		}
		_, _ = fmt.Fprintf(w, "    %d. %s %s\n", n+1, prog, s.Steps[a.Step].Command)
		if len(a.Covers) > 1 {
			_, _ = fmt.Fprintf(w, "       also reverses %d other change(s)\n", len(a.Covers)-1)
		}
	}
	if len(s.Blocked) > 0 {
		_, _ = fmt.Fprintln(w, "  not reversed:")
	}
	for _, b := range s.Blocked {
		if known(b.Step) {
			_, _ = fmt.Fprintf(w, "    %s %s: %s\n", s.Steps[b.Step].Method, s.Steps[b.Step].Path, b.Reason)
		}
	}
}
