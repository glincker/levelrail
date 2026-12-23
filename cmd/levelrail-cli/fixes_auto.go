package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

type fixesOutput struct {
	stdout, stderr io.Writer
	jsonOut        bool
	format         outputFlags
}

// runFixesAuto implements "fixes auto list|enable|disable" over /api/v1/fixes/standing.
func runFixesAuto(ctx context.Context, client *apiclient.Client, args []string, out fixesOutput) int {
	// ref: f14d3ce1c9b4
	action := "list"
	if len(args) > 0 {
		action = args[0]
	}
	switch {
	case action == "list" && len(args) <= 1:
		fixes, err := client.ListStandingFixes(ctx)
		if err != nil {
			return reportError(out.stdout, out.stderr, out.jsonOut, fmt.Errorf("list automatic fixes: %w", err))
		}
		return finishRender(out.stdout, out.stderr, out.format, fixes, func() { printStandingFixes(out.stdout, fixes) })
	case (action == "enable" || action == "disable") && len(args) == 2:
		f, err := client.SetStandingFix(ctx, args[1], action == "enable")
		if err != nil {
			return reportError(out.stdout, out.stderr, out.jsonOut, fmt.Errorf("%s automatic fix: %w", action, err))
		}
		return finishRender(out.stdout, out.stderr, out.format, f, func() { printStandingFixes(out.stdout, []apiclient.StandingFix{f}) })
	}
	return reportError(out.stdout, out.stderr, out.jsonOut, newValidationError("usage: fixes auto [list|enable <id>|disable <id>]"))
}

func printStandingFixes(out io.Writer, fixes []apiclient.StandingFix) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tAUTO\tSTATUS\tDETAIL")
	for _, f := range fixes {
		auto := "off"
		if f.Enabled {
			auto = "on"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", f.FixID, auto, f.Status, f.Message)
	}
	_ = tw.Flush()
}
