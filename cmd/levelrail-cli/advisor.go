package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/resourceadvisor"
	"github.com/glincker/levelrail/internal/rightsizing"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// runAdvisor dispatches "advisor <verb>": the beta resource advisor.
func runAdvisor(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, advisorUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, advisorUsage(prog))
		return exitOK
	case "findings":
		return runAdvisorFindings(prog, args[1:], stdout, stderr, lookupEnv)
	case "summary":
		return runAdvisorSummary(prog, args[1:], stdout, stderr, lookupEnv)
	case "apply":
		return runAdvisorApply(prog, args[1:], stdout, stderr, lookupEnv)
	case "dismiss", "snooze", "restore":
		return runAdvisorState(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	case "auto":
		return runAdvisorAuto(prog, args[1:], stdout, stderr, lookupEnv)
	case "price":
		return runAdvisorPrice(prog, args[1:], stdout, stderr, lookupEnv)
	case "enable", "disable":
		return runAdvisorSwitch(prog, args[0] == "enable", args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown advisor subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, advisorUsage(prog))
		return exitUsage
	}
}

func advisorUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s advisor findings [--resource app:NAME] [--severity S] [--all]   list resource advice (beta)
  %[1]s advisor summary                                              counts and the biggest savings
  %[1]s advisor apply <finding-id> [--yes] [--value N]               preview, then apply with --yes
  %[1]s advisor apply --kind idle --all [--yes]                      sleep every idle app the advisor found
  %[1]s advisor dismiss <finding-id>                                 hide a finding until restored
  %[1]s advisor snooze <finding-id> [--for 7d]                       hide a finding for a while
  %[1]s advisor restore <finding-id>                                 show a dismissed or snoozed finding again
  %[1]s advisor auto <app> [--opt-out | --opt-in]                    automatic apply status, or per-app opt out
  %[1]s advisor price <node> <amount> | --clear <node>               set a node's monthly price so savings show money
  %[1]s advisor enable|disable                                       switch the beta on or off for this instance

The resource advisor is in beta and off by default. It only suggests unless
you switch on the advisor.auto_apply runtime setting.
`, prog)
}

func formatAdvisorValue(a *resourceadvisor.Action, v int64) string {
	if a == nil {
		return ""
	}
	switch a.Type {
	case resourceadvisor.ActionSetMemoryLimit:
		if v == 0 {
			return "no limit"
		}
		return rightsizing.FormatMemory(v)
	case resourceadvisor.ActionSetCPULimit:
		if v == 0 {
			return "no limit"
		}
		return rightsizing.FormatCPU(v)
	case resourceadvisor.ActionEnableSleep:
		if v == 0 {
			return "never sleeps"
		}
		return fmt.Sprintf("sleep after %d idle minutes", v)
	}
	return ""
}

func runAdvisorFindings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "advisor findings", "print the findings as JSON to stdout and nothing else", stderr)
	resource := fs.String("resource", "", "only findings for this resource, such as app:web or database:main")
	severity := fs.String("severity", "", "only findings at or above this severity: info, suggest or warn")
	all := fs.Bool("all", false, "include dismissed and snoozed findings")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ListAdvisorFindings(context.Background(), apiclient.AdvisorFindingQuery{Resource: *resource, Severity: *severity, IncludeHidden: *all})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list advisor findings: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printAdvisorFindings(stdout, res.Findings) })
}

func printAdvisorFindings(out io.Writer, fs []apiclient.AdvisorFinding) {
	if len(fs) == 0 {
		_, _ = fmt.Fprintln(out, "no advice right now")
		return
	}
	for _, f := range fs {
		state := ""
		if f.State != "" {
			state = " (" + f.State + ")"
		}
		_, _ = fmt.Fprintf(out, "[%s] %s%s\n  id: %s\n  %s\n", f.Severity, f.Title, state, f.ID, f.Why)
		if f.Action != nil {
			if f.Appliable {
				_, _ = fmt.Fprintf(out, "  action: %s -> %s\n", formatAdvisorValue(f.Action, f.Action.Current), formatAdvisorValue(f.Action, f.Action.Value))
			}
			keys := make([]string, 0, len(f.Action.Settings))
			for k := range f.Action.Settings {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				_, _ = fmt.Fprintf(out, "  %s = %s\n", k, f.Action.Settings[k])
			}
			if f.Action.Instructions != "" {
				_, _ = fmt.Fprintf(out, "  how: %s\n", f.Action.Instructions)
			}
		}
		_, _ = fmt.Fprintln(out)
	}
}

func runAdvisorSummary(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "advisor summary", "print the summary as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetAdvisorSummary(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get advisor summary: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "findings: %d (warn %d, suggest %d, info %d), %d can be applied\n", res.Total, res.BySeverity["warn"], res.BySeverity["suggest"], res.BySeverity["info"], res.Actionable)
		if res.PendingData > 0 {
			_, _ = fmt.Fprintf(stdout, "not enough data yet: %d resources\n", res.PendingData)
		}
		if res.SavingMemoryBytes > 0 {
			_, _ = fmt.Fprintf(stdout, "estimated memory to reclaim: %s (%d MB)\n", rightsizing.FormatMemory(res.SavingMemoryBytes), res.ReclaimableMB)
		}
		if res.MonthlySavings != nil {
			_, _ = fmt.Fprintf(stdout, "estimated monthly savings: %.2f\n", *res.MonthlySavings)
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		for _, f := range res.TopSavings {
			_, _ = fmt.Fprintf(tw, "  %s\t%s\n", rightsizing.FormatMemory(f.Impact.SavingMemoryBytes+f.Impact.SavingDiskBytes), f.Title)
		}
		_ = tw.Flush()
	})
}

func runAdvisorApply(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	for _, a := range args {
		if a == "--all" || a == "-all" {
			return runAdvisorApplyAll(prog, args, stdout, stderr, lookupEnv)
		}
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "advisor apply", "print the preview or result as JSON to stdout and nothing else", stderr)
	yes := fs.Bool("yes", false, "apply the change; without it only the preview is shown")
	value := fs.Int64("value", 0, "with --yes, the previewed value: refused if the suggestion changed since")
	client, id, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "advisor apply", "finding id"}, lookupEnv)
	if !ok {
		return exitCode
	}
	pinned := *value
	if *yes && pinned == 0 {
		prev, err := client.ApplyAdvisorFinding(context.Background(), id, false, 0)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview advisor finding %q: %w", id, err))
		}
		if prev.Action != nil {
			pinned = prev.Action.Value
		}
	}
	res, err := client.ApplyAdvisorFinding(context.Background(), id, *yes, pinned)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("apply advisor finding %q: %w", id, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		var before, after int64
		switch res.Action.Type {
		case resourceadvisor.ActionSetMemoryLimit:
			before, after = res.Before.MemoryBytes, res.After.MemoryBytes
		case resourceadvisor.ActionSetCPULimit:
			before, after = res.Before.NanoCPUs, res.After.NanoCPUs
		case resourceadvisor.ActionEnableSleep:
			before, after = int64(res.Before.SleepIdleMinutes), int64(res.After.SleepIdleMinutes)
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s -> %s\n", res.Resource, formatAdvisorValue(res.Action, before), formatAdvisorValue(res.Action, after))
		switch {
		case res.Applied && res.AppliedLive:
			_, _ = fmt.Fprintln(stdout, "applied, and updated on the running container")
		case res.Applied:
			_, _ = fmt.Fprintln(stdout, "applied; takes effect on the next start or deploy")
		default:
			_, _ = fmt.Fprintf(stdout, "preview only, nothing changed. Run %s advisor apply %s --yes --value %d to apply.\n", prog, id, res.Action.Value)
		}
	})
}

func runAdvisorState(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "advisor "+verb, "print the finding as JSON to stdout and nothing else", stderr)
	duration := ""
	var forFlag *string
	if verb == "snooze" {
		forFlag = fs.String("for", "7d", "how long to hide the finding, such as 24h or 7d (at most 90d)")
	}
	client, id, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "advisor " + verb, "finding id"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if forFlag != nil {
		duration = strings.TrimSpace(*forFlag)
	}
	res, err := client.SetAdvisorFindingState(context.Background(), id, verb, duration)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s advisor finding %q: %w", verb, id, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		switch verb {
		case "snooze":
			_, _ = fmt.Fprintf(stdout, "snoozed %s until %s\n", id, res.SnoozedUntil)
		case "dismiss":
			_, _ = fmt.Fprintf(stdout, "dismissed %s\n", id)
		default:
			_, _ = fmt.Fprintf(stdout, "restored %s\n", id)
		}
	})
}

func runAdvisorSwitch(prog string, enable bool, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	verb := map[bool]string{true: "enable", false: "disable"}[enable]
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "advisor "+verb, "print the feature state as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.SetBetaFeature(context.Background(), string(experimental.ResourceAdvisor), enable)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s resource advisor: %w", verb, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		switch {
		case res.Locked:
			_, _ = fmt.Fprintln(stdout, "resource advisor is on through APP_EXPERIMENTAL; remove it there to turn it off")
		case res.Enabled:
			_, _ = fmt.Fprintln(stdout, "resource advisor (beta) is on")
		default:
			_, _ = fmt.Fprintln(stdout, "resource advisor is off")
		}
	})
}

func runAdvisorAuto(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "advisor auto", "print the status as JSON to stdout and nothing else", stderr)
	out := fs.Bool("opt-out", false, "never change this app's limits automatically")
	in := fs.Bool("opt-in", false, "allow automatic changes to this app again")
	client, app, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "advisor auto", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if *out && *in {
		_, _ = fmt.Fprintf(stderr, "%s: use --opt-out or --opt-in, not both\n", prog)
		return exitUsage
	}
	var res apiclient.AdvisorAutoApply
	var err error
	if *out || *in {
		res, err = client.SetAdvisorAutoApplyOptOut(context.Background(), app, *out)
	} else {
		res, err = client.GetAdvisorAutoApply(context.Background(), app)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("advisor auto %q: %w", app, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: automatic apply %s, opted out: %t\n", res.App, map[bool]string{true: "on", false: "off"}[res.Enabled], res.OptOut)
		if res.Status == "" {
			_, _ = fmt.Fprintln(stdout, "no automatic change yet")
			return
		}
		format := rightsizing.FormatMemory
		if res.Dimension == "cpu" {
			format = rightsizing.FormatCPU
		}
		_, _ = fmt.Fprintf(stdout, "last change: %s limit %s to %s at %s (%s) %s\n", res.Dimension, format(res.Before), format(res.After), res.AppliedAt, res.Status, res.Message)
		if res.BackoffUntil != "" {
			_, _ = fmt.Fprintf(stdout, "backing off until %s\n", res.BackoffUntil)
		}
	})
}

// runAdvisorPrice sets or clears one node's monthly price, which turns reclaimable memory into money.
func runAdvisorPrice(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "advisor price", "print the saved prices as JSON to stdout and nothing else", stderr)
	drop := fs.Bool("clear", false, "remove the price of this node")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) != 1+map[bool]int{true: 0, false: 1}[*drop] {
		_, _ = fmt.Fprintf(stderr, "usage: %s advisor price <node> <monthly-amount> | --clear <node>\n", prog)
		return exitUsage
	}
	prices := map[string]float64{}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	cur, err := client.GetRuntimeSetting(context.Background(), runtimesettings.KeyAdvisorNodePrices)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read node prices: %w", err))
	}
	if s, isStr := cur.Value.(string); isStr {
		if prices, err = runtimesettings.ParseNodePrices(s); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read node prices: %w", err))
		}
	}
	if *drop {
		delete(prices, rest[0])
	} else {
		amount, perr := strconv.ParseFloat(rest[1], 64)
		if perr != nil || amount <= 0 {
			_, _ = fmt.Fprintf(stderr, "%s: the monthly amount must be a positive number\n", prog)
			return exitUsage
		}
		prices[rest[0]] = amount
	}
	res, err := client.PutRuntimeSetting(context.Background(), runtimesettings.KeyAdvisorNodePrices, apiclient.RuntimeSettingWrite{Value: runtimesettings.FormatNodePrices(prices)})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("save node prices: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "node prices: %s\n", runtimesettings.FormatNodePrices(prices))
	})
}
