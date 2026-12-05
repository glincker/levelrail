package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	tuStatusPlanned = "planned"
	tuStatusStarted = "started"
	tuStatusSkipped = "skipped"
	tuWidth         = 80
	tuRunsShown     = 10
)

// tuText keeps server text to printable ASCII so it cannot move the cursor or forge lines.
func tuText(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e {
			return '?'
		}
		return r
	}, sanitizeServerText(s))
}

func tuClip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "~"
}

type tuAppList []string

func (l *tuAppList) String() string { return strings.Join(*l, ",") }
func (l *tuAppList) Set(v string) error {
	*l = append(*l, v)
	return nil
}

func tuUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps template-upgrade fleet [--json] [flags]
  %[1]s apps template-upgrade bulk [--app NAME ...] [flags]
  %[1]s apps template-upgrade bulk [--app NAME ...] --apply --confirm-token TOKEN [--yes] [flags]

"fleet" lists template apps with a newer catalog entry and says which may be
upgraded in bulk (low risk and automatic only). "bulk" is a dry run unless
--apply is given: it prints what would be upgraded or skipped and a confirm
token. Apply needs that token, so what you reviewed is what runs; it stops
matching as soon as an app or the catalog changes. Apply also needs --yes
or an interactive y/n.
`, prog)
}

func runAppsTemplateUpgrade(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, tuUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, tuUsage(prog))
		return exitOK
	case "fleet":
		return runTemplateUpgradeFleet(prog, args[1:], stdout, stderr, lookupEnv)
	case "bulk":
		return runTemplateUpgradeBulk(prog, args[1:], stdout, stderr, lookupEnv, stdin)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown apps template-upgrade subcommand %q\n\n%s", prog, args[0], tuUsage(prog))
	return exitUsage
}

func tuWhyNotBulk(it apiclient.TemplateUpgradeFleetItem) string {
	switch {
	case it.Risk != "low":
		return "risk is " + it.Risk
	case !it.Automatic:
		return "needs manual steps"
	}
	return "not eligible"
}

func runTemplateUpgradeFleet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "apps template-upgrade fleet", "print the fleet as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps template-upgrade fleet [flags]\n\nLists template apps that can move to a newer catalog entry. Read-only.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, jsonOut, of, code, ok := parseListClient(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr, lookupEnv)
	if !ok {
		return code
	}
	if fs.NArg() > 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("apps template-upgrade fleet takes no arguments"))
	}
	fleet, err := client.ListTemplateUpgrades(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list template upgrades: %w", err))
	}
	if fleet.Apps == nil {
		fleet.Apps = []apiclient.TemplateUpgradeFleetItem{}
	}
	for i := range fleet.Apps {
		a := &fleet.Apps[i]
		a.AppID, a.TemplateID, a.FromVersion, a.ToVersion, a.Risk = tuText(a.AppID), tuText(a.TemplateID), tuText(a.FromVersion), tuText(a.ToVersion), tuText(a.Risk)
	}
	for i := range fleet.RecentRuns {
		r := &fleet.RecentRuns[i]
		r.AppID, r.State, r.Message, r.StartedAt, r.FinishedAt = tuText(r.AppID), tuText(r.State), tuText(r.Message), tuText(r.StartedAt), tuText(r.FinishedAt)
	}
	return writeScheduledTaskResult(stdout, stderr, of, fleet, func() {
		printTemplateUpgradeFleet(stdout, fleet)
		printTemplateUpgradeRuns(stdout, fleet.RecentRuns)
	})
}

func printTemplateUpgradeFleet(out io.Writer, f apiclient.TemplateUpgradeFleet) {
	if len(f.Apps) == 0 {
		_, _ = fmt.Fprintln(out, "no template app has an upgrade available")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tTEMPLATE\tFROM\tTO\tRISK\tBULK")
	eligible := 0
	var notes []string
	for _, it := range f.Apps {
		bulk := "no"
		if it.BulkEligible {
			bulk = "yes"
			eligible++
		} else {
			notes = append(notes, tuClip(fmt.Sprintf("  %s: %s", it.AppID, tuWhyNotBulk(it)), tuWidth))
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", tuClip(it.AppID, 18), tuClip(it.TemplateID, 14), tuClip(it.FromVersion, 9), tuClip(it.ToVersion, 9), it.Risk, bulk)
	}
	_ = tw.Flush()
	if len(notes) > 0 {
		_, _ = fmt.Fprintln(out, "\nnot eligible for bulk:")
		for _, n := range notes {
			_, _ = fmt.Fprintln(out, n)
		}
	}
	_, _ = fmt.Fprintf(out, "\n%d upgradable, %d eligible for bulk, %d not\n", len(f.Apps), eligible, len(f.Apps)-eligible)
}

func printTemplateUpgradeRuns(out io.Writer, runs []apiclient.TemplateUpgradeRun) {
	if len(runs) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "\nlatest upgrade run per app:")
	for i, r := range runs {
		if i == tuRunsShown {
			_, _ = fmt.Fprintf(out, "  %d more, use --json\n", len(runs)-tuRunsShown)
			return
		}
		_, _ = fmt.Fprintln(out, tuClip(fmt.Sprintf("  %-18s %-15s %s", tuClip(r.AppID, 18), r.State, r.StartedAt), tuWidth))
	}
}

func runTemplateUpgradeBulk(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "apps template-upgrade bulk", "print the result as JSON to stdout and nothing else", stderr)
	var apps tuAppList
	fs.Var(&apps, "app", "limit the run to this app (repeatable); default is every eligible app")
	apply := fs.Bool("apply", false, "start the upgrades; without it only a dry run is done")
	confirm := fs.String("confirm-token", "", "the token a dry run printed, required with --apply")
	yes := fs.Bool("yes", false, "skip the y/n question with --apply")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, tuUsage(prog))
		fs.PrintDefaults()
	}
	client, jsonOut, of, code, ok := parseListClient(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr, lookupEnv)
	if !ok {
		return code
	}
	if fs.NArg() > 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("apps template-upgrade bulk takes no arguments, name apps with --app"))
	}
	if *apply && *confirm == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--apply needs --confirm-token: run %s first without --apply to see the plan and get the token", tuCommand(prog, apps, false, "")))
	}
	if !*apply && *confirm != "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--confirm-token only applies with --apply"))
	}
	if *apply {
		if err := confirmAction(stdin, stderr, "Upgrade the apps in this plan", *yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	dry := !*apply
	resp, err := client.BulkTemplateUpgrade(context.Background(), apiclient.TemplateUpgradeBulkRequest{Apps: apps, DryRun: &dry, ConfirmToken: *confirm})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("bulk template upgrade: %w", err))
	}
	if resp.Results == nil {
		resp.Results = []apiclient.TemplateUpgradeBulkResult{}
	}
	resp.ConfirmToken = tuText(resp.ConfirmToken)
	failed := 0
	for i := range resp.Results {
		r := &resp.Results[i]
		r.AppID, r.FromVersion, r.ToVersion, r.Risk, r.Status, r.Code, r.Message = tuText(r.AppID), tuText(r.FromVersion), tuText(r.ToVersion), tuText(r.Risk), tuText(r.Status), tuText(r.Code), tuText(r.Message)
		if !resp.DryRun && r.Status != tuStatusStarted && r.Status != tuStatusSkipped {
			failed++
		}
	}
	rc := writeScheduledTaskResult(stdout, stderr, of, resp, func() { printTemplateUpgradeBulk(stdout, prog, apps, resp) })
	if rc == exitOK && failed > 0 {
		// Same code as a deploy that converged as a failure: the calls worked, an app did not.
		return exitDeployFailed
	}
	return rc
}

func tuCommand(prog string, apps []string, apply bool, token string) string {
	var b strings.Builder
	b.WriteString(prog + " apps template-upgrade bulk")
	for _, a := range apps {
		b.WriteString(" --app " + a)
	}
	if apply {
		b.WriteString(" --apply --confirm-token " + token)
	}
	return b.String()
}

func printTemplateUpgradeBulk(out io.Writer, prog string, apps []string, resp apiclient.TemplateUpgradeBulkResponse) {
	var did, skipped, bad int
	for _, r := range resp.Results {
		switch r.Status {
		case tuStatusPlanned, tuStatusStarted:
			did++
		case tuStatusSkipped:
			skipped++
		default:
			bad++
		}
		line := fmt.Sprintf("%-18s %s -> %s  %s  %s", tuClip(r.AppID, 18), tuClip(r.FromVersion, 9), tuClip(r.ToVersion, 9), r.Risk, tuStatusLabel(resp.DryRun, r.Status))
		if r.Code != "" {
			line += " (" + r.Code + ")"
		}
		_, _ = fmt.Fprintln(out, tuClip(strings.TrimRight(line, " "), tuWidth))
		if r.Message != "" {
			_, _ = fmt.Fprintln(out, tuClip("    "+r.Message, tuWidth))
		}
	}
	if resp.DryRun {
		_, _ = fmt.Fprintf(out, "\ndry run: nothing changed. %d would upgrade, %d skipped, %d would be refused (limit %d apps)\n", did, skipped, bad, resp.MaxApps)
		if did > 0 && resp.ConfirmToken != "" {
			_, _ = fmt.Fprintf(out, "confirm token: %s\nIt has no clock, it stops matching when an app or the catalog changes.\nTo apply: %s\n", resp.ConfirmToken, tuCommand(prog, apps, true, resp.ConfirmToken))
		}
		return
	}
	_, _ = fmt.Fprintf(out, "\n%d started, %d skipped, %d failed\n", did, skipped, bad)
}

func tuStatusLabel(dry bool, status string) string {
	switch {
	case dry && status == tuStatusPlanned:
		return "would upgrade"
	case dry && status != tuStatusSkipped:
		return "would be refused"
	case status == tuStatusStarted:
		return "upgrade started"
	case status == tuStatusSkipped:
		return "skipped"
	}
	return "failed (" + status + ")"
}

var _ flag.Value = (*tuAppList)(nil)
