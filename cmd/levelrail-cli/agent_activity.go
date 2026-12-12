package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

func runAgentActivity(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4961fd34c741
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "agent-activity", "print agent activity as a JSON array to stdout and nothing else", stderr)
	var limitFlag int
	var failedFlag bool
	var sinceFlag, untilFlag, agentFlag, searchFlag string
	fs.IntVar(&limitFlag, "limit", 0, "max entries to return (default: server default)")
	fs.StringVar(&agentFlag, "agent", "", "only entries made with a token labeled with this agent name")
	fs.StringVar(&searchFlag, "search", "", "case-insensitive substring match across actor, ability, method, path and remote address")
	fs.BoolVar(&failedFlag, "failed", false, "only failed requests (status code 400 or higher)")
	fs.StringVar(&sinceFlag, "since", "", `only entries newer than this: a duration like "24h" or "7d", or an RFC3339 timestamp`)
	fs.StringVar(&untilFlag, "until", "", "only entries older than this: a duration ago or an RFC3339 timestamp")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s agent-activity [flags]\n\nTimeline of what tokens, MCP clients and AI agents did, newest first, with the deploy approvals they decided. Needs a root token.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	now := time.Now()
	sinceTS, err := resolveAuditTime(sinceFlag, now)
	if err == nil {
		untilFlag, err = resolveAuditTime(untilFlag, now)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n\n", prog, err)
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	entries, err := client.ListAgentActivity(context.Background(), listAuditLogOptions{Limit: limitFlag, Search: searchFlag, FailedOnly: failedFlag, Agent: agentFlag, Since: sinceTS, Until: untilFlag})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list agent activity: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, entries, func() {
		if len(entries) == 0 {
			_, _ = fmt.Fprintln(stdout, "no agent activity")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "TIME\tAGENT\tCLIENT\tMETHOD\tPATH\tSTATUS\tAPPROVAL")
		for _, e := range entries {
			who := e.AgentName
			if who == "" {
				who = e.ActorName
			}
			approval := "-"
			if e.ApprovalID != "" {
				approval = e.ApprovalDecision + " " + e.ApprovalID
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n", e.CreatedAt, who, dashIfEmpty(e.ClientKind), e.Method, e.Path, e.StatusCode, approval)
		}
		_ = tw.Flush()
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
