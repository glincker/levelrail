package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

// runErrorsIssues is `apps errors issues <app>`: the repository issues opened from the app's errors.
func runErrorsIssues(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: bd2018fd3a87
	label := "apps errors issues"
	usage := fmt.Sprintf("Usage:\n  %s %s <app> [flags]\n%s", prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	app, ok := requireOneArg(c.fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	list, err := c.client.ListErrorIssueLinks(context.Background(), app)
	if err != nil {
		return c.fail(fmt.Errorf("list issues for %q: %w", app, err))
	}
	return c.render(list, func() {
		if len(list.Issues) == 0 {
			_, _ = fmt.Fprintln(stdout, "no issues opened from this app's errors")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "NUMBER\tREF\tURL")
		for _, i := range list.Issues {
			_, _ = fmt.Fprintf(tw, "#%d\t%s\t%s\n", i.Number, safeTerminalText(i.Ref), safeTerminalText(i.URL))
		}
		_ = tw.Flush()
	})
}
