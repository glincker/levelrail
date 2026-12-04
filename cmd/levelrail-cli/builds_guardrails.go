package main

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runBuildsGuardrails implements "builds guardrails [show]".
func runBuildsGuardrails(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0a384e6b8f38
	if len(args) > 0 && args[0] == "show" {
		args = args[1:]
	}
	c, code, ok := parseBuildsCall(prog, "builds guardrails", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if len(c.rest) != 0 {
		return reportError(stdout, stderr, c.jsonO, newValidationError("builds guardrails takes no arguments besides show"))
	}
	g, err := c.client.GetBuildGuardrails(bg())
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds guardrails: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, g, func() { printBuildGuardrails(stdout, g) })
}

func limitText(n int, unit string) string {
	if n <= 0 {
		return "unlimited"
	}
	return fmt.Sprintf("%d%s", n, unit)
}

func secondsText(n int) string {
	if n <= 0 {
		return "unlimited"
	}
	return (time.Duration(n) * time.Second).String()
}

func printBuildGuardrails(w io.Writer, g apiclient.BuildGuardrails) {
	_, _ = fmt.Fprintf(w, "overall: %s\n", g.Level)
	for _, n := range g.Nodes {
		_, _ = fmt.Fprintf(w, "\n%s: %s, %s server, caps %s\n", n.Name, n.Level, n.Tier, n.Enforcement)
		if n.Known {
			_, _ = fmt.Fprintf(w, "capacity: %d CPUs, %d MiB, %d MiB for apps, %d MiB free for builds\n",
				n.Capacity.CPUs, n.Capacity.RAMMB, n.Capacity.AppsMB, n.Capacity.PoolMB)
		} else {
			_, _ = fmt.Fprintln(w, "capacity: unknown")
		}
		if n.Envelope.Exhausted {
			_, _ = fmt.Fprintln(w, "warning:  not enough free memory for one build; free memory or build on another server")
		}
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		e, s := n.Effective, n.Envelope
		_, _ = fmt.Fprintln(tw, "limit\tin effect\tsafe default")
		_, _ = fmt.Fprintf(tw, "builds at once\t%s\t%s\n", limitText(e.MaxConcurrent, ""), limitText(s.MaxConcurrent, ""))
		_, _ = fmt.Fprintf(tw, "memory per build\t%s\t%s\n", limitText(e.MemoryMB, " MiB"), knownText(n.Known, limitText(s.MemoryMB, " MiB")))
		_, _ = fmt.Fprintf(tw, "cpu per build\t%s\t%s\n", limitText(e.CPUMillis, "m"), knownText(n.Known, limitText(s.CPUMillis, "m")))
		_, _ = fmt.Fprintf(tw, "timeout\t%s\t%s\n", secondsText(e.TimeoutSeconds), secondsText(s.TimeoutSeconds))
		_ = tw.Flush()
		for _, f := range n.Findings {
			_, _ = fmt.Fprintf(w, "%s %s: %s\n", f.Level, f.Field, f.Message)
		}
	}
}

func knownText(known bool, v string) string {
	if !known {
		return "unknown"
	}
	return v
}
