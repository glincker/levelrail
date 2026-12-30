package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const backtestShown = 10

func alertsTuneUsage(prog string) string {
	// ref: b147be6a5e54
	return fmt.Sprintf(`Usage:
  %[1]s alerts tune [--days 7] [--app NAME]              list rules that need attention, changes nothing
  %[1]s alerts tune --apply [--rule ID]... [--yes]       set the suggested limits after showing old and new
  %[1]s alerts tune --apply --dry-run                    show what --apply would change
  %[1]s alerts tune --remove --rule ID [--yes]           remove a rule that is always muted or watches a deleted app
  %[1]s alerts backtest <app> <rule-id> [--threshold X] [--for 10m] [--days 7]

"tune" finds rules that fire too often, keep switching, are always muted,
get no data, or have no channel. A limit is only suggested when a replay of
the past readings shows that every long firing would still have fired.
"backtest" answers how often one rule would have fired with another limit.
`, prog)
}

type tuneFlags struct {
	days                       int
	app                        string
	rules                      stringList
	apply, remove, dryRun, yes bool
}

func tuneCommand(stderr io.Writer) apiCmd {
	var f tuneFlags
	return apiCmd{
		label: "alerts tune",
		usage: alertsTuneUsage,
		setup: func(fs *flag.FlagSet) {
			fs.IntVar(&f.days, "days", 7, "days of history to look at")
			fs.StringVar(&f.app, "app", "", "only rules of this app")
			fs.Var(&f.rules, "rule", "only this rule, by id or name (repeatable)")
			fs.BoolVar(&f.apply, "apply", false, "set the suggested limits")
			fs.BoolVar(&f.remove, "remove", false, "remove the rule named with --rule")
			fs.BoolVar(&f.dryRun, "dry-run", false, "with --apply or --remove, change nothing")
			fs.BoolVar(&f.yes, "yes", false, "skip the confirmation prompt")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if f.days < 1 {
				return nil, nil, newValidationError("--days must be 1 or more")
			}
			if f.apply && f.remove {
				return nil, nil, newValidationError("use --apply or --remove, not both")
			}
			if f.remove && len(f.rules) != 1 {
				return nil, nil, newValidationError("--remove needs exactly one --rule ID")
			}
			tuning, err := c.ListAlertTuning(ctx, f.days, f.app)
			if err != nil {
				return nil, nil, err
			}
			ids := slices.Clone([]string(f.rules))
			named := make([]namedRef, len(tuning.Rows))
			for i, r := range tuning.Rows {
				named[i] = namedRef{r.RuleID, r.RuleName}
			}
			for i, v := range ids {
				if ids[i], err = matchRef("rule", "alert rule", v, named, stderr); err != nil {
					return nil, nil, err
				}
			}
			tuning.Rows = pickRules(tuning.Rows, ids)
			if !f.apply && !f.remove {
				return tuning, func(w io.Writer) { printTuning(w, tuning) }, nil
			}
			return applyTuning(ctx, c, tuning.Rows, f, stderr)
		},
	}
}

func pickRules(rows []apiclient.AlertTuningRow, ids []string) []apiclient.AlertTuningRow {
	if len(ids) == 0 {
		return rows
	}
	return slices.DeleteFunc(rows, func(r apiclient.AlertTuningRow) bool { return !slices.Contains(ids, r.RuleID) })
}

func applyTuning(ctx context.Context, c *Client, rows []apiclient.AlertTuningRow, f tuneFlags, stderr io.Writer) (any, func(io.Writer), error) {
	var items []apiclient.AlertTuningChange
	for _, r := range rows {
		switch {
		case f.remove && slices.Contains(r.Actions, "remove"):
			items = append(items, apiclient.AlertTuningChange{RuleID: r.RuleID, Action: "remove", ConfirmName: r.RuleName})
			_, _ = fmt.Fprintf(stderr, "remove rule %q (%s): %s\n", r.RuleName, r.RuleID, r.Reason)
		case f.apply && r.Suggestion != nil && slices.Contains(r.Actions, "set_limit"):
			next := r.Suggestion.AlertRuleLimit
			items = append(items, apiclient.AlertTuningChange{RuleID: r.RuleID, Action: "set_limit", Old: r.Current, New: &next})
			_, _ = fmt.Fprintf(stderr, "%s / %s: %s -> %s (%s)\n", orDash(r.App), r.RuleName, ruleLimitText(r.Comparator, r.Current), ruleLimitText(r.Comparator, &next), firingsText(r.Suggestion))
		}
	}
	if len(items) == 0 {
		return nil, nil, newValidationError("nothing to change: no listed rule offers this to you")
	}
	if !f.dryRun {
		question := fmt.Sprintf("Change %d alert rule(s)", len(items))
		if f.remove {
			question = "Remove this alert rule"
		}
		if err := confirmAction(os.Stdin, stderr, question, f.yes, "--yes"); err != nil {
			return nil, nil, err
		}
	}
	res, err := c.ApplyAlertTuning(ctx, items, f.dryRun)
	if err != nil {
		return nil, nil, err
	}
	if !f.dryRun && res.Applied == 0 {
		return nil, nil, fmt.Errorf("nothing was changed: %s", res.Results[0].Message)
	}
	return res, func(w io.Writer) { printTuningResults(w, res) }, nil
}

func ruleLimitText(comparator string, l *apiclient.AlertRuleLimit) string {
	if l == nil {
		return "-"
	}
	text := strconv.FormatFloat(l.Threshold, 'f', -1, 64)
	if comparator != "" {
		text = comparator + " " + text
	}
	if l.ForDuration != "" {
		text += " for " + l.ForDuration
	}
	return text
}

func firingsText(s *apiclient.AlertTuningSuggestion) string {
	prefix := ""
	if s.AtLeast {
		prefix = "at least "
	}
	return fmt.Sprintf("%s%d firings, was %d", prefix, s.FiringsThen, s.FiringsNow)
}

func printTuning(out io.Writer, t apiclient.AlertTuning) {
	if len(t.Rows) == 0 {
		_, _ = fmt.Fprintf(out, "%d alert rules checked over %d days, nothing to tune\n", t.Checked, t.Days)
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RULE\tAPP\tNAME\tFINDING\tFIRINGS\tWHY\tNEXT")
	for _, r := range t.Rows {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", r.RuleID, orDash(r.App), r.RuleName, r.Finding, r.Firings, r.Reason, tuningNext(r))
	}
	_ = tw.Flush()
}

func tuningNext(r apiclient.AlertTuningRow) string {
	setChannel := ""
	if r.Finding == "no_channel" && r.App != "" {
		setChannel = "apps alerts update " + r.App + " " + r.RuleID + " --channel-id ID"
	}
	switch {
	case r.Suggestion != nil:
		next := fmt.Sprintf("%s -> %s (%s)", ruleLimitText(r.Comparator, r.Current), ruleLimitText(r.Comparator, &r.Suggestion.AlertRuleLimit), firingsText(r.Suggestion))
		if setChannel != "" {
			next += "; " + setChannel
		}
		return next
	case r.SilenceID != "":
		return "alerts silences delete " + r.SilenceID
	case slices.Contains(r.Actions, "remove"):
		return "alerts tune --remove --rule " + r.RuleID
	case setChannel != "":
		return setChannel
	default:
		return "look at the cause: alerts history --rule " + r.RuleID
	}
}

func printTuningResults(out io.Writer, res apiclient.AlertTuningApplied) {
	for _, r := range res.Results {
		_, _ = fmt.Fprintf(out, "%s %s: %s", orDash(r.RuleName), r.Action, r.Status)
		if r.Message != "" {
			_, _ = fmt.Fprintf(out, " (%s)", r.Message)
		}
		_, _ = fmt.Fprintln(out)
		if r.Status == "applied" && r.Action == "set_limit" && r.Old != nil && r.App != "" {
			wait := r.Old.ForDuration
			if wait == "" {
				wait = "0s"
			}
			_, _ = fmt.Fprintf(out, "  undo: apps alerts update %s %s --threshold %s --for-duration %s\n", r.App, r.RuleID, strconv.FormatFloat(r.Old.Threshold, 'f', -1, 64), wait)
		}
	}
}

func backtestCommand() apiCmd {
	var (
		threshold, wait string
		days            int
	)
	return apiCmd{
		label: "alerts backtest",
		usage: alertsTuneUsage,
		args:  2,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&threshold, "threshold", "", "limit to test, default the rule's own")
			fs.StringVar(&wait, "for", "", "how long the condition must hold, e.g. 10m or 0s, default the rule's own")
			fs.IntVar(&days, "days", 7, "days of past data to test on")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			q := apiclient.AlertBacktestQuery{Days: days}
			if threshold != "" {
				v, err := strconv.ParseFloat(threshold, 64)
				if err != nil {
					return nil, nil, newValidationError("--threshold %q must be a number", threshold)
				}
				q.Threshold = &v
			}
			if wait != "" {
				if _, err := time.ParseDuration(wait); err != nil {
					return nil, nil, newValidationError("--for %q must be a duration such as 10m", wait)
				}
				q.For = &wait
			}
			res, err := c.BacktestAlertRule(ctx, pos[0], pos[1], q)
			return res, func(w io.Writer) { printBacktest(w, res) }, err
		},
	}
}

func printBacktest(out io.Writer, b apiclient.AlertBacktest) {
	if !b.Testable || b.Current == nil || b.Candidate == nil {
		_, _ = fmt.Fprintf(out, "cannot be tested: %s\n", b.Reason)
		return
	}
	atLeast := ""
	if b.AtLeast {
		atLeast = "at least "
	}
	_, _ = fmt.Fprintf(out, "last %d days of %s\n", b.Days, b.Metric)
	_, _ = fmt.Fprintf(out, "now   %s: fired %s%d times\n", ruleLimitText(b.Comparator, &b.Current.AlertRuleLimit), atLeast, b.Current.Count)
	_, _ = fmt.Fprintf(out, "test  %s: would have fired %s%d times\n", ruleLimitText(b.Comparator, &b.Candidate.AlertRuleLimit), atLeast, b.Candidate.Count)
	if b.AtLeast {
		_, _ = fmt.Fprintf(out, "older readings are averages of %s, so short peaks may be missing\n", time.Duration(b.ResolutionSeconds)*time.Second)
	}
	for i, f := range b.Candidate.Firings {
		if i == backtestShown {
			_, _ = fmt.Fprintf(out, "  and %d more, use --json for all\n", len(b.Candidate.Firings)-i)
			break
		}
		until := "still firing"
		if f.Until != nil {
			until = "until " + f.Until.Format(time.RFC3339)
		}
		_, _ = fmt.Fprintf(out, "  %s %s, peak %s\n", f.At.Format(time.RFC3339), until, strconv.FormatFloat(f.Peak, 'g', 4, 64))
	}
}
