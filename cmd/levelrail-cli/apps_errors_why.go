package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runErrorsWhy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps errors why"
	markdown := false
	usage := fmt.Sprintf("Usage:\n  %s %s <app> <fingerprint> [flags]\n\nShows the deploy that was live when the error first appeared and the commits in it.\nCommits that change a file in the stack trace come first.\n\nFlags:\n  --markdown  print an issue ready to paste, without request data\n%s", prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&markdown, "markdown", false, "print an issue ready to paste")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() != 2 {
		_, _ = fmt.Fprintf(stderr, "%s: %s needs an app name and a fingerprint\n", prog, label)
		return exitUsage
	}
	app, fp := c.fs.Arg(0), c.fs.Arg(1)
	s, err := c.client.GetErrorSuspects(context.Background(), app, fp)
	if err != nil {
		return c.fail(fmt.Errorf("find the likely cause of %q for %q: %w", fp, app, err))
	}
	return c.render(s, func() {
		if markdown {
			_, _ = fmt.Fprint(stdout, s.Markdown)
			return
		}
		printErrorSuspects(stdout, prog, app, s)
	})
}

func printErrorSuspects(out io.Writer, prog, app string, s apiclient.ErrorSuspects) {
	_, _ = fmt.Fprintf(out, "first seen %s\n", s.FirstSeen.UTC().Format(time.RFC3339))
	if d := s.Deploy; d != nil {
		how := "it was live at that time"
		if s.MatchedBy == "release" {
			how = "the error reported this release"
		}
		_, _ = fmt.Fprintf(out, "likely introduced in deploy %s (%s)\n  image %s, live %s\n", d.DeployID, how, d.Image, d.LiveAt.UTC().Format(time.RFC3339))
	}
	if len(s.Commits) > 0 {
		_, _ = fmt.Fprintf(out, "\ncommits in that deploy (%d of %d):\n", len(s.Commits), s.CommitsTotal)
	}
	for _, c := range s.Commits {
		mark := "      "
		if c.Likely {
			mark = "likely"
		}
		_, _ = fmt.Fprintf(out, "  %s  %s  %s", mark, shortSHA(c.SHA), c.Summary)
		if c.Author != "" {
			_, _ = fmt.Fprintf(out, " (%s)", c.Author)
		}
		_, _ = fmt.Fprintln(out)
		if len(c.Files) > 0 {
			_, _ = fmt.Fprintf(out, "          changes %s\n", strings.Join(c.Files, ", "))
		}
	}
	if len(s.Notes) > 0 {
		_, _ = fmt.Fprintln(out)
	}
	for _, n := range s.Notes {
		_, _ = fmt.Fprintf(out, "note: %s\n", n.Message)
	}
	_, _ = fmt.Fprintf(out, "\n%s\n", errorWhyNextStep(prog, app, s))
}

// errorWhyNextStep gives exactly one command for the likely cause: env when
// the code did not change, rollback for a live suspect deploy, else logs.
func errorWhyNextStep(prog, app string, s apiclient.ErrorSuspects) string {
	for _, n := range s.Notes {
		if n.Code == "same_commit" {
			return fmt.Sprintf("the code did not change, so check the settings: %s apps env list %s", prog, app)
		}
	}
	if s.Deploy != nil && s.Deploy.Live && s.Previous != nil {
		return fmt.Sprintf("that deploy is still live. To go back: %s apps deploys rollback-to %s %s", prog, app, s.Previous.DeployID)
	}
	return fmt.Sprintf("to see what happened: %s apps logs %s", prog, app)
}
