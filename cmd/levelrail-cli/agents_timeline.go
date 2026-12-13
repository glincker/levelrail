package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"text/tabwriter"
	"time"
)

type cliTimelineUndo struct {
	Kind   string `json:"kind"`
	Method string `json:"method"`
	Path   string `json:"path"`
}

type cliTimelineEntry struct {
	CreatedAt  string           `json:"created_at"`
	Method     string           `json:"method"`
	Path       string           `json:"path"`
	StatusCode int              `json:"status_code"`
	Risk       string           `json:"risk,omitempty"`
	Undo       *cliTimelineUndo `json:"undo,omitempty"`
}

func agentsTimelineUsage(prog string) string {
	// ref: 3bab7fc1eb6e
	return fmt.Sprintf(`  %[1]s agents timeline <id> [--since D] [--until D] [--limit N] [--json]

timeline lists one agent's actions, newest first. A deploy, rollback, delete or config change
shows its risk and, when a restore point or earlier deploy is recorded, the call that undoes it.
`, prog)
}

func runAgentsTimeline(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, usernameP, passwordP, apiURLP, profileP, jsonOutP, outputP, queryP := sessionFlagSet(prog, "agents timeline", "print the timeline as JSON", stderr)
	since := fs.String("since", "", `only entries newer than this: a duration like "24h" or "7d", or an RFC3339 timestamp`)
	until := fs.String("until", "", "only entries older than this: a duration ago or an RFC3339 timestamp")
	limit := fs.Int("limit", 0, "max entries (default: server default)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, agentsTimelineUsage(prog)) }
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, ferr := resolveOutputFormat(*jsonOutP, *outputP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: agents timeline requires an agent id\n\n%s", prog, agentsTimelineUsage(prog))
		return exitUsage
	}
	now := time.Now()
	sinceTS, err := resolveAuditTime(*since, now)
	var untilTS string
	if err == nil {
		untilTS, err = resolveAuditTime(*until, now)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
		return exitUsage
	}
	ctx := context.Background()
	sc, _, err := loggedInSessionClient(ctx, sessionFlags{*usernameP, *passwordP, *apiURLP, *profileP}, prog, lookupEnv, stdin, stderr)
	if err != nil {
		return reportError(stdout, stderr, *jsonOutP, err)
	}
	q := url.Values{}
	if sinceTS != "" {
		q.Set("since", sinceTS)
	}
	if untilTS != "" {
		q.Set("until", untilTS)
	}
	if *limit > 0 {
		q.Set("limit", strconv.Itoa(*limit))
	}
	path := "/api/v1/agents/" + pathEscape(fs.Arg(0)) + "/timeline"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out []cliTimelineEntry
	if err := sc.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return reportError(stdout, stderr, *jsonOutP, fmt.Errorf("agents timeline: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, outputFlags{format, *queryP}, out, func() {
		if len(out) == 0 {
			_, _ = fmt.Fprintln(stdout, "no activity")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "TIME\tMETHOD\tPATH\tSTATUS\tRISK\tUNDO")
		for _, e := range out {
			undo := "-"
			if e.Undo != nil {
				undo = e.Undo.Method + " " + e.Undo.Path
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", e.CreatedAt, e.Method, e.Path, e.StatusCode, dashIfEmpty(e.Risk), undo)
		}
		_ = tw.Flush()
	})
}
