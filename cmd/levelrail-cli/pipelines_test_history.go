package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runPipelinesTests(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 3f0042bb69e6
	c := newPipelineCmd(prog, "pipelines tests", "print the test history as JSON", stdout, stderr)
	var q apiclient.PipelineTestsQuery
	flaky := c.fs.Bool("flaky", false, "only flaky tests")
	newFailures := c.fs.Bool("new-failures", false, "only tests that started failing in the latest run")
	test := c.fs.Int64("test", 0, "show one test's results by its ID")
	c.fs.StringVar(&q.Ref, "ref", "", "only runs of this ref")
	c.fs.StringVar(&q.Job, "job", "", "only tests of this job")
	c.fs.StringVar(&q.Search, "search", "", "only tests whose suite, class or name contains this")
	c.fs.IntVar(&q.Limit, "limit", 0, "rows per page (server default 50, at most 200)")
	c.fs.IntVar(&q.Offset, "offset", 0, "rows to skip")
	mute := c.fs.Bool("mute", false, "mute the --test test: its failures no longer fail the job")
	reason := c.fs.String("reason", "", "why the test is muted, required with --mute")
	days := c.fs.Int("days", 0, "how many days the mute lasts, required with --mute")
	unmute := c.fs.Int64("unmute", 0, "remove a mute by its ID")
	client, pos, of, jsonOut, code, ok := c.parse(args, 2, 2, lookupEnv)
	if !ok {
		return code
	}
	if *flaky && *newFailures {
		_, _ = fmt.Fprintf(stderr, "%s: --flaky and --new-failures are exclusive\n", prog)
		return exitUsage
	}
	if *flaky {
		q.Filter = "flaky"
	}
	if *newFailures {
		q.Filter = "new_failures"
	}
	if *mute && (*test <= 0 || strings.TrimSpace(*reason) == "" || *days <= 0 || *unmute != 0) {
		_, _ = fmt.Fprintf(stderr, "%s: --mute needs --test, --reason and --days, and cannot be used with --unmute\n", prog)
		return exitUsage
	}
	if *unmute > 0 {
		if err := client.UnmutePipelineTest(context.Background(), pos[0], pos[1], *unmute); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("remove mute %d of pipeline %q: %w", *unmute, pos[1], err))
		}
		return c.write(of, map[string]int64{"unmuted": *unmute}, func() { _, _ = fmt.Fprintf(stdout, "mute %d removed\n", *unmute) })
	}
	if *mute {
		m, err := client.MutePipelineTest(context.Background(), pos[0], pos[1], *test, *reason, *days)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("mute test %d of pipeline %q: %w", *test, pos[1], err))
		}
		return c.write(of, m, func() {
			_, _ = fmt.Fprintf(stdout, "muted until %s (mute %d)\n", m.ExpiresAt.Format(time.RFC3339), m.ID)
		})
	}
	if *test > 0 {
		detail, err := client.GetPipelineTest(context.Background(), pos[0], pos[1], *test, q)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("test %d of pipeline %q: %w", *test, pos[1], err))
		}
		return c.write(of, detail, func() { printPipelineTestDetail(stdout, detail) })
	}
	page, err := client.ListPipelineTests(context.Background(), pos[0], pos[1], q)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("tests of pipeline %q: %w", pos[1], err))
	}
	return c.write(of, page, func() { printPipelineTests(stdout, page) })
}

// testTitle is the display name; its parts come from the code under test.
func testTitle(t apiclient.PipelineTestSummary) string {
	return terminalSafe(strings.TrimSpace(t.Class + " " + t.Name))
}

const testsTruncatedNote = "older results were not read, narrow with --ref, --job or --search"

func printPipelineTests(out io.Writer, p apiclient.PipelineTestPage) {
	if p.Truncated {
		defer func() { _, _ = fmt.Fprintln(out, testsTruncatedNote) }()
	}
	// Before the list, so a mute shows even when no test matches the filter.
	for _, m := range p.Mutes {
		_, _ = fmt.Fprintf(out, "muted (mute %d) %s in job %s until %s: %s\n", m.ID, terminalSafe(strings.TrimSpace(m.Class+" "+m.Name)),
			terminalSafe(m.Job), m.ExpiresAt.Format(time.RFC3339), terminalSafe(m.Reason))
	}
	if len(p.Tests) == 0 {
		_, _ = fmt.Fprintf(out, "no tests to show (%d total)\n", p.Total)
		return
	}
	if r := p.LatestRun; r != nil {
		_, _ = fmt.Fprintf(out, "latest run #%d on %s\n", r.Number, terminalSafe(r.Ref))
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tJOB\tTEST\tRUNS\tFAILED\tLAST\tNOTE")
	for _, t := range p.Tests {
		var notes []string
		if t.NewlyFailing {
			notes = append(notes, fmt.Sprintf("new failure, passed in run #%d", t.LastPassNumber))
		}
		if t.Mute != nil {
			notes = append(notes, "muted until "+t.Mute.ExpiresAt.Format(time.DateOnly))
		}
		if t.Flaky {
			notes = append(notes, "flaky: "+terminalSafe(t.FlakyReason))
		}
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%d\t%d\t%s\t%s\n", t.ID, terminalSafe(t.Job), testTitle(t), t.Runs, t.Failed, t.LastStatus, strings.Join(notes, "; "))
	}
	_ = tw.Flush()
	if shown := p.Offset + len(p.Tests); shown < p.Total {
		_, _ = fmt.Fprintf(out, "%d of %d shown, continue with --offset %d\n", len(p.Tests), p.Total, shown)
	}
}

func printPipelineTestDetail(out io.Writer, d apiclient.PipelineTestDetail) {
	if d.Truncated {
		defer func() { _, _ = fmt.Fprintln(out, "older results were not read") }()
	}
	_, _ = fmt.Fprintf(out, "%s (job %s)\n", testTitle(d.Test), terminalSafe(d.Test.Job))
	if d.Test.Flaky {
		_, _ = fmt.Fprintf(out, "flaky: %s\n", terminalSafe(d.Test.FlakyReason))
	}
	if m := d.Test.Mute; m != nil {
		_, _ = fmt.Fprintf(out, "muted until %s (mute %d): %s\n", m.ExpiresAt.Format(time.RFC3339), m.ID, terminalSafe(m.Reason))
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RUN\tREF\tCOMMIT\tRESULT\tMS")
	for _, r := range d.Results {
		status := r.Status
		if r.Mixed {
			status += " (mixed)"
		}
		_, _ = fmt.Fprintf(tw, "#%d\t%s\t%s\t%s\t%d\n", r.RunNumber, terminalSafe(r.Ref), terminalSafe(r.CommitSHA[:min(12, len(r.CommitSHA))]), status, r.DurationMS)
	}
	_ = tw.Flush()
	if shown := d.Offset + len(d.Results); shown < d.Total {
		_, _ = fmt.Fprintf(out, "%d of %d shown, continue with --offset %d\n", len(d.Results), d.Total, shown)
	}
}
