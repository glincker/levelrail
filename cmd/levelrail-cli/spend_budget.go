package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func spendBudgetUsage(prog string) string {
	// ref: 94afdc02fba2
	return fmt.Sprintf(`Usage:
  %[1]s spend budget list
  %[1]s spend budget summary
  %[1]s spend budget set --scope instance|team|user [--scope-id ID] [--provider NAME] --amount 150.00 --currency USD [--mode lock|warn] [--warn-percent N] [--max-per-server 40] [--note TEXT] [--version N]
  %[1]s spend budget delete ID

A budget limits what Levelrail may commit per month for cloud servers it
creates, summed from the monthly price of each server it still holds. Amounts
are decimal strings. An instance budget covers the whole install; team and
user budgets are optional and only matter on multi user installs. Writes need
a root token. The count is Levelrail's own tracked servers, not the provider
bill, so keep a spend limit at the provider too.
`, prog)
}

func runSpendBudget(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, spendBudgetUsage(prog))
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, spendBudgetUsage(prog))
		return exitOK
	case "list", "summary", "set", "delete":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown spend budget subcommand %q\n\n", prog, verb)
		_, _ = fmt.Fprint(stderr, spendBudgetUsage(prog))
		return exitUsage
	}
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "spend budget "+verb, "print the result as JSON to stdout and nothing else", stderr)
	scope := fs.String("scope", "", "instance, team or user (set)")
	scopeID := fs.String("scope-id", "", "team or user id (set)")
	provider := fs.String("provider", "", "limit to one provider, empty for all (set)")
	amount := fs.String("amount", "", "monthly limit as a decimal such as 150.00 (set)")
	currency := fs.String("currency", "", "3 letter currency code (set)")
	mode := fs.String("mode", "", "lock refuses creates, warn only marks them (set)")
	warn := fs.Int("warn-percent", 0, "warning level in percent, 0 uses the default (set)")
	perServer := fs.String("max-per-server", "", "highest monthly price of one server (set)")
	note := fs.String("note", "", "free text (set)")
	version := fs.Int("version", 0, "version you last read, a stale one is refused (set)")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(what string, err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", what, err))
	}
	switch verb {
	case "list":
		items, err := client.ListSpendBudgets(ctx)
		if err != nil {
			return fail("list budgets", err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, items, func() { printSpendBudgets(stdout, items) })
	case "summary":
		sum, err := client.SpendBudgetSummary(ctx)
		if err != nil {
			return fail("budget summary", err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, sum, func() { printSpendSummary(stdout, sum) })
	case "delete":
		if fs.NArg() != 1 {
			_, _ = fmt.Fprint(stderr, spendBudgetUsage(prog))
			return exitUsage
		}
		if err := client.DeleteSpendBudget(ctx, fs.Arg(0)); err != nil {
			return fail("delete budget", err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"id": fs.Arg(0), "status": "deleted"}, func() {
			_, _ = fmt.Fprintf(stdout, "budget %s deleted\n", fs.Arg(0))
		})
	}
	if strings.TrimSpace(*scope) == "" || strings.TrimSpace(*amount) == "" || strings.TrimSpace(*currency) == "" {
		_, _ = fmt.Fprintln(stderr, "set needs --scope, --amount and --currency")
		return exitUsage
	}
	saved, err := client.PutSpendBudget(ctx, apiclient.SpendBudgetPut{
		ScopeType: *scope, ScopeID: *scopeID, Provider: *provider, Amount: *amount, Currency: *currency, Enforcement: *mode,
		WarnThresholdPercent: *warn, MaxPricePerServer: *perServer, Note: *note, Version: *version,
	})
	if err != nil {
		return fail("set budget", err)
	}
	return writeScheduledTaskResult(stdout, stderr, of, saved, func() {
		_, _ = fmt.Fprintf(stdout, "budget %s set to %s %s per month (version %d)\n", saved.ID, saved.Amount, saved.Currency, saved.Version)
	})
}

func printSpendBudgets(w io.Writer, items []apiclient.SpendBudget) {
	if len(items) == 0 {
		_, _ = fmt.Fprintln(w, "no spend budgets set")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tSCOPE\tPROVIDER\tAMOUNT\tMODE\tVERSION")
	for _, b := range items {
		scope := b.ScopeType
		if b.ScopeID != "" {
			scope += ":" + b.ScopeID
		}
		prov := b.Provider
		if prov == "" {
			prov = "all"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s %s\t%s\t%d\n", b.ID, scope, prov, b.Amount, b.Currency, b.Enforcement, b.Version)
	}
	_ = tw.Flush()
}

func printSpendSummary(w io.Writer, sum apiclient.SpendBudgetSummary) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SCOPE\tPROVIDER\tCOMMITTED\tLIMIT\tREMAINING\tUSED\tSTATE")
	for _, r := range sum.Scopes {
		scope := r.ScopeType
		if r.ScopeID != "" {
			scope += ":" + r.ScopeID
		}
		prov := r.Provider
		if prov == "" {
			prov = "all"
		}
		if r.State == "unset" {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t-\t-\t-\t-\tunset\n", scope, prov)
			continue
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s %s\t%s\t%s\t%d%%\t%s\n", scope, prov, r.Committed, r.Currency, r.Amount, r.Remaining, r.Percent, r.State)
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintln(w, "\n"+sum.Note)
}
