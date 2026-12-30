package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsAddressesUsage(prog string) string {
	// ref: 3adebe4666e6
	return fmt.Sprintf(`Usage:
  %[1]s apps addresses [<app>] [--check] [--fix] [--yes] [flags]

Lists variables that call another app at a wrong address. Values are never
shown, only the variable name, host and port. Secret variables are not read.

--check connects from each calling container, so it needs root (the same right
as exec). Listing without it needs only read access.
--fix shows the plan: the old and new address and any allow rule. Add --yes to
apply it. Adding a rule needs root; without it that finding is left unchanged.
A localhost address or a port is changed only after a check failed, so use
--check --fix for those. An app that cannot be changed does not stop the others.
%[2]s`, prog, commonFlagsHelp)
}

func addressText(e apiclient.AppAddressEndpoint) string {
	s := e.Host
	if e.Port != 0 {
		s = net.JoinHostPort(e.Host, strconv.Itoa(e.Port))
	}
	if e.Scheme != "" {
		s = e.Scheme + "://" + s
	}
	return s
}

func addressFixText(f apiclient.AppAddressFinding) string {
	var parts []string
	if f.NewAddr != nil {
		parts = append(parts, addressText(f.Current)+" -> "+addressText(*f.NewAddr))
	}
	if f.Rule != nil {
		parts = append(parts, "allow "+f.Rule.From+" and "+f.Rule.To)
	}
	if len(parts) == 0 {
		return "none (" + f.NoFix + ")"
	}
	return strings.Join(parts, "; ")
}

func runAppsAddresses(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps addresses", "print the response as JSON to stdout and nothing else", stderr)
	check := fs.Bool("check", false, "connect from each calling container to confirm the findings")
	fix := fs.Bool("fix", false, "show the fix plan")
	yes := fs.Bool("yes", false, "with --fix, apply the plan")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsAddressesUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 1 {
		return usageError(stderr, prog, "apps addresses takes at most one app name")
	}
	app := fs.Arg(0)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var list apiclient.AppAddressList
	var err error
	if *check {
		list, err = client.CheckAppAddresses(ctx, apiclient.AppAddressCheckRequest{App: app})
	} else {
		list, err = client.ListAppAddresses(ctx, app, "")
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("app addresses: %w", err))
	}
	if *fix {
		return fixAppAddresses(ctx, client, list, *yes, stdout, stderr, jsonOut, of.Format, of.Query)
	}
	if rerr := renderResult(stdout, of.Format, of.Query, list, func() {
		if len(list.Findings) == 0 {
			_, _ = fmt.Fprintln(stdout, "No wrong addresses found.")
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		for _, f := range list.Findings {
			checked := f.Check
			if checked == "" {
				checked = "not run"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\n\tfix: %s\n\tcheck: %s\n", f.App, f.Message, addressFixText(f), checked)
		}
		for _, n := range list.NotChecked {
			_, _ = fmt.Fprintf(tw, "%s\t%s is a secret: not checked\n", n.App, n.Key)
		}
		_ = tw.Flush()
	}); rerr != nil {
		_, _ = fmt.Fprintln(stderr, rerr)
		return exitCodeForError(rerr)
	}
	return exitOK
}

// addressFixRow is one app's result, or why it has none.
type addressFixRow struct {
	apiclient.AppAddressFixResult
	Error string `json:"error,omitempty"`
}

// addressFixNote says what an outcome leaves to do.
func addressFixNote(item apiclient.AppAddressFixItem) string {
	switch {
	case item.Status == "check_again":
		return "the port was not changed: run --check again"
	case item.Status == "rebuild_maybe":
		return "saved, but a rebuild may be needed if the value is built into the app"
	case item.Reason == "rule_not_applied":
		return "applying the private networks failed, so the rule was removed; another app may be the cause: see private-networks map and the server log"
	}
	return ""
}

// fixAppAddresses plans per app and, with apply, confirms exactly the plan it printed. An app that
// fails, a locked one for example, is recorded and the rest go on.
func fixAppAddresses(ctx context.Context, client *apiclient.Client, list apiclient.AppAddressList, apply bool, stdout, stderr io.Writer, jsonOut bool, format outputFormat, query string) int {
	ids := map[string][]string{}
	var apps []string
	needCheck := 0
	for _, f := range list.Findings {
		if !f.Fixable {
			if f.NoFix == "check_first" {
				needCheck++
			}
			continue
		}
		if !slices.Contains(apps, f.App) {
			apps = append(apps, f.App)
		}
		ids[f.App] = append(ids[f.App], f.ID)
	}
	results := []addressFixRow{}
	code := exitOK
	for _, app := range apps {
		dryRun := true
		req := apiclient.AppAddressFixRequest{IDs: ids[app], DryRun: &dryRun}
		res, err := client.FixAppAddresses(ctx, app, req)
		if err == nil && apply {
			dryRun = false
			req.PlanHash = res.PlanHash
			res, err = client.FixAppAddresses(ctx, app, req)
		}
		var dry *apiclient.DryRunError
		if errors.As(err, &dry) {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if err != nil {
			code = exitCheckFailed
			results = append(results, addressFixRow{AppAddressFixResult: apiclient.AppAddressFixResult{App: app, DryRun: !apply, Items: []apiclient.AppAddressFixItem{}}, Error: sanitizeServerText(err.Error())})
			continue
		}
		for _, item := range res.Items {
			if apply && (item.Status == "refused" || item.Status == "failed") {
				code = exitCheckFailed
			}
		}
		results = append(results, addressFixRow{AppAddressFixResult: res})
	}
	if rerr := renderResult(stdout, format, query, results, func() {
		if len(results) == 0 {
			_, _ = fmt.Fprintln(stdout, "Nothing to fix automatically.")
		}
		for _, res := range results {
			if res.Error != "" {
				_, _ = fmt.Fprintf(stdout, "%s: not fixed: %s\n", res.App, res.Error)
			}
			for _, item := range res.Items {
				_, _ = fmt.Fprintf(stdout, "%s %s: %s [%s %s]\n", res.App, item.Finding.Key, addressFixText(item.Finding), item.Status, item.Reason)
				if item.Command != "" {
					_, _ = fmt.Fprintf(stdout, "  an admin can run: %s\n", item.Command)
				}
				if note := addressFixNote(item); note != "" {
					_, _ = fmt.Fprintf(stdout, "  %s\n", note)
				}
			}
			if res.Restarted {
				_, _ = fmt.Fprintf(stdout, "%s restarted\n", res.App)
			}
			if res.RebuildRequired {
				_, _ = fmt.Fprintf(stdout, "%s needs a rebuild: the value is built into the app\n", res.App)
			}
		}
		if !apply && len(results) > 0 {
			_, _ = fmt.Fprintln(stdout, "Nothing changed. Add --yes to apply.")
		}
		if needCheck > 0 {
			_, _ = fmt.Fprintf(stdout, "%d left alone: these are fixed only after a check fails. Add --check.\n", needCheck)
		}
	}); rerr != nil {
		_, _ = fmt.Fprintln(stderr, rerr)
		return exitCodeForError(rerr)
	}
	return code
}
