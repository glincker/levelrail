package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSystemHostFacts implements "system host-facts".
func runSystemHostFacts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b13bd5bbbc5e
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "system host-facts", "print the result as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s system host-facts\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetHostFacts(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("system host-facts: %w", err))
	}
	return finishRender(stdout, stderr, of, res, func() { printCrashFacts(stdout, res) })
}

func printCrashFacts(out io.Writer, r apiclient.HostFacts) {
	s := r.FailedServices
	switch {
	case !s.Supported:
		_, _ = fmt.Fprintf(out, "failed services: not checked (%s)\n", safeTerminalText(s.Note))
	case len(s.Failed) == 0:
		_, _ = fmt.Fprintln(out, "failed services: none")
	default:
		_, _ = fmt.Fprintf(out, "failed services: %d\n", len(s.Failed))
		for _, u := range s.Failed {
			_, _ = fmt.Fprintf(out, "  %s  %s\n    why: %s\n", safeTerminalText(u.Name), safeTerminalText(u.Description), safeTerminalText(u.Command))
		}
	}
	c := r.Conntrack
	if !c.Supported {
		_, _ = fmt.Fprintln(out, "connection tracking: not available")
	} else {
		_, _ = fmt.Fprintf(out, "connection tracking: %d of %d (%d%%, warns at %d%%)\n", c.Used, c.Limit, c.Percent, c.WarnPercent)
		if c.Warn {
			_, _ = fmt.Fprintf(out, "  %s\n", safeTerminalText(c.Fix))
		}
	}
	z := r.Zombies
	if !z.Supported {
		_, _ = fmt.Fprintln(out, "zombie processes: not available")
		return
	}
	_, _ = fmt.Fprintf(out, "zombie processes: %d\n", z.Total)
	for _, p := range z.Parents {
		owner := p.App
		if owner == "" {
			owner = p.Container
		}
		_, _ = fmt.Fprintf(out, "  %d left by %s (pid %d) %s\n    %s\n", p.Count, safeTerminalText(p.Name), p.PID, safeTerminalText(owner), safeTerminalText(p.Advice))
	}
}

// runSystemDiskFolders implements "system disk folders [--path DIR]".
func runSystemDiskFolders(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "system disk folders", "print the result as JSON to stdout and nothing else", stderr)
	path := fs.String("path", "", "folder on the server to look in (default /)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s system disk folders [--path DIR]\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetDiskFolders(context.Background(), *path)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("system disk folders: %w", err))
	}
	return finishRender(stdout, stderr, of, res, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "SIZE\tFOLDER")
		for _, f := range res.Folders {
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", humanBytes(f.Bytes), safeTerminalText(f.Path))
		}
		_ = tw.Flush()
		_, _ = fmt.Fprintf(stdout, "\n%s under %s\n", humanBytes(res.Bytes), safeTerminalText(res.Path))
		if res.TimedOut || res.DepthCapped || res.Unreadable > 0 || res.OtherFilesystems > 0 {
			_, _ = fmt.Fprintf(stdout, "incomplete: timed out %t, depth capped %t, %d unreadable, %d other filesystems skipped\n", res.TimedOut, res.DepthCapped, res.Unreadable, res.OtherFilesystems)
		}
	})
}
