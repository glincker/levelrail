package main

import (
	"flag"
	"fmt"
	"io"
)

// runBuildsLogDiff implements "builds logdiff <id> [--against ID]".
func runBuildsLogDiff(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: f28c9aa8c19a
	var against string
	c, code, ok := parseBuildsCall(prog, "builds logdiff", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&against, "against", "", "compare with this build ID (default: the last good build before it)")
	})
	if !ok {
		return code
	}
	if len(c.rest) != 1 {
		return usageError(stderr, prog, "builds logdiff takes one build ID")
	}
	b, err := c.client.GetBuild(bg(), c.rest[0])
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds logdiff: %w", err))
	}
	d, err := c.client.GetBuildLogDiff(bg(), b.App, b.ID, against)
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds logdiff: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, d, func() {
		if d.Identical {
			_, _ = fmt.Fprintf(stdout, "no differences from build %s\n", d.AgainstID)
			return
		}
		_, _ = fmt.Fprintf(stdout, "compared with build %s: %d new lines, %d missing\n", d.AgainstID, d.NewLines, d.MissingLines)
		if s := d.FirstStage; s != nil {
			_, _ = fmt.Fprintf(stdout, "first divergent stage: %s (%s, was %s)\n", s.Stage, s.After, buildOrDash(s.Before))
		}
		if f := d.FirstDivergence; f != nil {
			_, _ = fmt.Fprintf(stdout, "\nfirst new line (line %d):\n", f.Line)
			for _, l := range f.Context {
				_, _ = fmt.Fprintf(stdout, "    %s\n", l)
			}
			_, _ = fmt.Fprintf(stdout, "  > %s\n", f.Text)
		}
		for _, p := range d.ChangedPackages {
			_, _ = fmt.Fprintf(stdout, "package %s: %s -> %s\n", p.Name, buildOrDash(p.Before), buildOrDash(p.After))
		}
		for _, l := range d.NewErrors {
			_, _ = fmt.Fprintf(stdout, "error: %s\n", l)
		}
		for _, l := range d.NewWarnings {
			_, _ = fmt.Fprintf(stdout, "warning: %s\n", l)
		}
	})
}
