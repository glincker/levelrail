package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

func runServiceMap(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 690a28a00f51
	const label = "service-map"
	usage := fmt.Sprintf("Usage:\n  %s %s [--window 1h] [flags]   app to app calls, error share and p95 from stored traces\n%s", prog, label, commonFlagsHelp)
	var window string
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&window, "window", "", "how far back to look, for example 15m or 6h (default: 1h)")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: %s takes no arguments\n\n%s", prog, label, usage)
		return exitUsage
	}
	res, err := c.client.GetServiceMap(context.Background(), window)
	if err != nil {
		return c.fail(fmt.Errorf("get service map: %w", err))
	}
	return c.render(res, func() {
		over := time.Duration(res.WindowSeconds) * time.Second
		if res.Truncated {
			_, _ = fmt.Fprintf(stdout, "truncated: only the newest %d inbound spans were read, counts are a sample\n", res.SpanLimit)
		}
		if len(res.Edges) == 0 {
			_, _ = fmt.Fprintf(stdout, "no calls between apps seen in the last %s. This is not a health signal: edges need tracing on both apps and propagated trace context.\n", over)
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "FROM\tTO\tCALLS\tERRORS\tERROR %\tP95 MS\tSTATE")
		for _, e := range res.Edges {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%.1f\t%.1f\t%s\n", e.From, e.To, e.Calls, e.Errors, e.ErrorShare*100, e.P95Ms, e.State)
		}
		_ = tw.Flush()
	})
}
