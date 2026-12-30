package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type fixesOutput struct {
	stdout, stderr io.Writer
	jsonOut        bool
	format         outputFlags
	all, yes       bool
}

// runFixesAuto implements "fixes auto list|enable|disable" over /api/v1/fixes/standing.
func runFixesAuto(ctx context.Context, client *apiclient.Client, args []string, out fixesOutput) int {
	// ref: f14d3ce1c9b4
	action := "list"
	if len(args) > 0 {
		action = args[0]
	}
	switch {
	case out.all && action == "enable" && len(args) == 1:
		return enableAllStandingFixes(ctx, client, out)
	case out.all && action != "list":
		return reportError(out.stdout, out.stderr, out.jsonOut, newValidationError("--all goes with \"fixes auto enable\" and no fix id"))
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
	return reportError(out.stdout, out.stderr, out.jsonOut, newValidationError("usage: fixes auto [list|enable <id>|enable --all [--yes]|disable <id>]"))
}

func printStandingFixes(out io.Writer, fixes []apiclient.StandingFix) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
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

type standingEnableFailure struct {
	FixID string `json:"fix_id"`
	Error string `json:"error"`
}

type standingEnableResult struct {
	Enabled []string                `json:"enabled"`
	Failed  []standingEnableFailure `json:"failed"`
}

// enableAllStandingFixes turns on every safe fix that is off, after saying what each does.
func enableAllStandingFixes(ctx context.Context, client *apiclient.Client, out fixesOutput) int {
	fixes, err := client.ListStandingFixes(ctx)
	if err != nil {
		return reportError(out.stdout, out.stderr, out.jsonOut, fmt.Errorf("list automatic fixes: %w", err))
	}
	off := slices.DeleteFunc(fixes, func(f apiclient.StandingFix) bool { return f.Enabled })
	res := standingEnableResult{Enabled: []string{}, Failed: []standingEnableFailure{}}
	if len(off) == 0 {
		return finishRender(out.stdout, out.stderr, out.format, res, func() {
			_, _ = fmt.Fprintln(out.stdout, "every safe fix already applies automatically, nothing changed")
		})
	}
	limit := standingHourlyLimit(ctx, client)
	for _, f := range off {
		what := f.Title
		if d, perr := client.PreviewFix(ctx, f.FixID); perr == nil && d.Why != "" {
			what += ": " + d.Why
		}
		_, _ = fmt.Fprintf(out.stderr, "%s\n  %s\n  limit: %s\n", f.FixID, what, limit)
	}
	if !out.yes {
		if !deployFixAsks(stdinSource, out.yes, out.jsonOut) {
			return reportError(out.stdout, out.stderr, out.jsonOut, newValidationError("nothing changed: turning on %d automatic fixes needs confirmation, pass --yes", len(off)))
		}
		if !askYes(bufio.NewReader(stdinSource), out.stderr, fmt.Sprintf("Turn on automatic apply for these %d fixes?", len(off))) {
			return reportError(out.stdout, out.stderr, out.jsonOut, newValidationError("cancelled, nothing changed"))
		}
	}
	code := exitOK
	for _, f := range off {
		if _, err := client.SetStandingFix(ctx, f.FixID, true); err != nil {
			res.Failed = append(res.Failed, standingEnableFailure{f.FixID, err.Error()})
			code = exitCodeForError(err)
			continue
		}
		res.Enabled = append(res.Enabled, f.FixID)
	}
	if c := finishRender(out.stdout, out.stderr, out.format, res, func() {
		if len(res.Enabled) > 0 {
			_, _ = fmt.Fprintf(out.stdout, "turned on: %s\n", strings.Join(res.Enabled, ", "))
		}
		for _, f := range res.Failed {
			_, _ = fmt.Fprintf(out.stdout, "not turned on: %s (%s)\n", f.FixID, f.Error)
		}
	}); c != exitOK {
		return c
	}
	return code
}

// standingHourlyLimit reads the server's per-fix cap, 0 or unreadable means the built-in one.
func standingHourlyLimit(ctx context.Context, client *apiclient.Client) string {
	s, err := client.GetRuntimeSetting(ctx, runtimesettings.KeyFixitMaxPerHour)
	if err == nil {
		if n, perr := strconv.Atoi(fmt.Sprint(s.Value)); perr == nil && n > 0 {
			return fmt.Sprintf("at most %d applies an hour", n)
		}
	}
	return "the server's built-in cap on applies per hour"
}

// printAutoFixHint names the first hand-applied fix that could run on its own. Callers
// print it once per run; a list error stays silent because the fix already succeeded.
func printAutoFixHint(ctx context.Context, client *apiclient.Client, prog string, applied []string, stderr io.Writer) {
	if len(applied) == 0 {
		return
	}
	fixes, err := client.ListStandingFixes(ctx)
	if err != nil {
		return
	}
	for _, f := range fixes {
		if !f.Enabled && slices.Contains(applied, f.FixID) {
			_, _ = fmt.Fprintf(stderr, "next: %s fixes auto enable %s   (apply this automatically from now on)\n", prog, f.FixID)
			return
		}
	}
}
