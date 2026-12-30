package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
)

func runSavedQueriesWatch(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1539e50a22ca
	var every, when string
	var threshold float64
	c, code, ok := parseDBAccess(prog, "databases saved-queries watch", "databases saved-queries watch <database> <id> --every 5m --when above [--threshold N] [flags]", args, 2, "a database name and a saved query id", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&every, "every", "5m", "how often to run the query, such as 5m or 1h")
		fs.StringVar(&when, "when", "above", "condition on the first cell: above, below, equals or changes")
		fs.Float64Var(&threshold, "threshold", 0, "the number to compare with; changes ignores it")
	})
	if !ok {
		return code
	}
	w, err := c.client.PutDatabaseQueryWatch(context.Background(), c.rest[0], c.rest[1], every, when, threshold)
	if err != nil {
		return c.fail(fmt.Errorf("watch saved query %q on database %q: %w", c.rest[1], c.rest[0], err))
	}
	return c.result(w, func() {
		_, _ = fmt.Fprintf(stdout, "watching %s every %s, alert when %s\n", oneLine(w.SavedQueryName, 60), safeTerminalText(w.Interval), safeTerminalText(w.Condition))
	})
}

func runSavedQueriesUnwatch(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	c, code, ok := parseDBAccess(prog, "databases saved-queries unwatch", "databases saved-queries unwatch <database> <id> --yes [flags]", args, 2, "a database name and a saved query id", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&yes, "yes", false, "stop watching; without it nothing is sent")
	})
	if !ok {
		return code
	}
	if !yes {
		_, _ = fmt.Fprintf(stdout, "would stop watching saved query %q on database %q; add --yes to proceed\n", safeTerminalText(c.rest[1]), safeTerminalText(c.rest[0]))
		return exitOK
	}
	if err := c.client.DeleteDatabaseQueryWatch(context.Background(), c.rest[0], c.rest[1]); err != nil {
		return c.fail(fmt.Errorf("unwatch saved query %q on database %q: %w", c.rest[1], c.rest[0], err))
	}
	return c.result(map[string]any{"deleted": true}, func() { _, _ = fmt.Fprintln(stdout, "watch removed") })
}

func runSavedQueriesWatches(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseDBAccess(prog, "databases saved-queries watches", "databases saved-queries watches <database> [flags]", args, 1, "a database name", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	rows, err := c.client.ListDatabaseQueryWatches(context.Background(), c.rest[0])
	if err != nil {
		return c.fail(fmt.Errorf("list watches of database %q: %w", c.rest[0], err))
	}
	return c.result(rows, func() {
		if len(rows) == 0 {
			_, _ = fmt.Fprintln(stdout, "no watched queries")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tEVERY\tCONDITION\tSTATE\tLAST")
		for _, w := range rows {
			last := "-"
			if w.LastValue != nil {
				last = strconv.FormatFloat(*w.LastValue, 'f', -1, 64)
			}
			cond := w.Condition
			if cond != "changes" {
				cond += " " + strconv.FormatFloat(w.Threshold, 'f', -1, 64)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", safeTerminalText(w.SavedQueryID), oneLine(w.SavedQueryName, 40), safeTerminalText(w.Interval), safeTerminalText(cond), safeTerminalText(w.State), last)
		}
		_ = tw.Flush()
	})
}
