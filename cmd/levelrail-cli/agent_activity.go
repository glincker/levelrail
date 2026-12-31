package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"
)

func runAgentActivity(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4961fd34c741
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "agent-activity", "print agent activity as a JSON array to stdout and nothing else", stderr)
	var limitFlag int
	var failedFlag, reportFlag bool
	var daysFlag int
	var sinceFlag, untilFlag, agentFlag, searchFlag string
	fs.IntVar(&limitFlag, "limit", 0, "max entries to return (default: server default)")
	fs.StringVar(&agentFlag, "agent", "", "only entries made with a token labeled with this agent name")
	fs.StringVar(&searchFlag, "search", "", "case-insensitive substring match across actor, ability, method, path and remote address")
	fs.BoolVar(&failedFlag, "failed", false, "only failed requests (status code 400 or higher)")
	fs.StringVar(&sinceFlag, "since", "", `only entries newer than this: a duration like "24h" or "7d", or an RFC3339 timestamp`)
	fs.StringVar(&untilFlag, "until", "", "only entries older than this: a duration ago or an RFC3339 timestamp")
	fs.BoolVar(&reportFlag, "report", false, "sum per agent what was changed, held, refused and undone instead of listing calls")
	fs.IntVar(&daysFlag, "days", 0, "days the report covers (default: 7)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s agent-activity [flags]\n  %s agent-activity report [--days N] [flags]\n\nTimeline of what tokens, MCP clients and AI agents did, newest first, with the deploy approvals they decided. Needs a root token.\n\nFlags:\n", prog, prog))
	// The flag parser stops at the first word, so take "report" off before it.
	subReport := len(args) > 0 && args[0] == "report"
	if subReport {
		args = args[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 0 {
		if fs.NArg() == 1 && fs.Arg(0) == "report" {
			_, _ = fmt.Fprintf(stderr, "%s: put \"report\" first: %s agent-activity report [flags]\n\n", prog, prog)
		} else {
			_, _ = fmt.Fprintf(stderr, "%s: unexpected argument %q\n\n", prog, fs.Arg(0))
		}
		fs.Usage()
		return exitUsage
	}
	reportFlag = reportFlag || subReport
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
	if reportFlag {
		return runAgentReport(client, daysFlag, stdout, stderr, jsonOut, of)
	}
	entries, err := client.ListAgentActivity(context.Background(), listAuditLogOptions{Limit: limitFlag, Search: searchFlag, FailedOnly: failedFlag, Agent: agentFlag, Since: sinceTS, Until: untilFlag})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list agent activity: %w", err))
	}
	return writeResult(stdout, stderr, of, entries, func() {
		if len(entries) == 0 {
			_, _ = fmt.Fprintln(stdout, "no agent activity")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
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
	})
}

func runAgentReport(client *Client, days int, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	report, err := client.GetAgentReport(context.Background(), days)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("agent report: %w", err))
	}
	return writeResult(stdout, stderr, of, report, func() {
		if len(report.Agents) == 0 {
			_, _ = fmt.Fprintf(stdout, "no agent activity in the last %d days\n", report.Days)
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "AGENT\tCHANGES\tHELD\tREFUSED\tFAILED\tUNDONE\tTOUCHED")
		for _, a := range report.Agents {
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%d\t%s\n", a.Agent, a.Changes, a.Held, a.Refused, a.Failed, a.Undone, dashIfEmpty(strings.Join(a.Targets, ", ")))
		}
		_ = tw.Flush()
		if report.Truncated {
			_, _ = fmt.Fprintln(stdout, "older activity is not counted: the row cap was reached")
		}
	})
}
