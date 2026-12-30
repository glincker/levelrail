package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func fleetErrorsUsage(prog string) string {
	// ref: 1be787f8ad57
	return fmt.Sprintf(`Usage:
  %[1]s errors list [--project P] [--app a,b] [--new|--returned] [--status S] [--since 24h] [--search TEXT] [flags]
  %[1]s errors causes [--project P] [--since 24h] [flags]       errors of several apps with one shared cause
  %[1]s errors resolve --cause ID [--dry-run] [--yes] [flags]   resolve every error of one cause
  %[1]s errors ignore --cause ID [--dry-run] [--yes] [flags]

The errors of one app are under "%[1]s apps errors".
`, prog)
}

func runFleetErrors(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stdout, fleetErrorsUsage(prog))
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	switch args[0] {
	case "list":
		return runFleetErrorsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "causes":
		return runFleetErrorCauses(prog, args[1:], stdout, stderr, lookupEnv)
	case "resolve":
		return runFleetErrorsSet(prog, "resolve", "resolved", args[1:], stdout, stderr, lookupEnv)
	case "ignore":
		return runFleetErrorsSet(prog, "ignore", "ignored", args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown errors subcommand %q\n\n%s", prog, args[0], fleetErrorsUsage(prog))
	return exitUsage
}

func bindFleetErrorFilters(fs *flag.FlagSet, o *apiclient.FleetErrorOptions) {
	fs.StringVar(&o.Project, "project", "", "project name or id")
	fs.StringVar(&o.App, "app", "", "comma separated app names")
	fs.StringVar(&o.Since, "since", "", "duration or RFC3339 time")
}

func runFleetErrorsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var o apiclient.FleetErrorOptions
	var onlyNew, returned bool
	c, code, ok := parseCLICall(prog, "errors list", fleetErrorsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		bindFleetErrorFilters(fs, &o)
		fs.StringVar(&o.Status, "status", "", "open (default), resolved, ignored or all")
		fs.StringVar(&o.Text, "search", "", "text in the title")
		fs.IntVar(&o.Limit, "limit", 0, "maximum errors")
		fs.BoolVar(&onlyNew, "new", false, "only errors first seen in the window")
		fs.BoolVar(&returned, "returned", false, "only errors that came back after being resolved")
	})
	if !ok {
		return code
	}
	switch {
	case onlyNew && returned:
		return c.invalid("use --new or --returned, not both")
	case onlyNew:
		o.Only = "new"
	case returned:
		o.Only = "returned"
	}
	list, err := c.client.ListFleetErrors(context.Background(), o)
	if err != nil {
		return c.fail(fmt.Errorf("list errors: %w", err))
	}
	return c.render(list, func() {
		if len(list.Issues) == 0 {
			_, _ = fmt.Fprintln(stdout, "no errors in that window")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tFINGERPRINT\tSTATUS\tCOUNT\tLAST SEEN\tTITLE")
		for _, i := range list.Issues {
			status := i.Status
			if i.Regressed {
				status += " (returned)"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", i.App, i.Fingerprint, status, i.Count,
				time.Unix(0, i.LastSeenNs).UTC().Format(time.RFC3339), safeTerminalText(i.Title))
		}
		_ = tw.Flush()
		if list.Truncated {
			_, _ = fmt.Fprintln(stdout, "more errors exist, narrow the filters")
		}
	})
}

func runFleetErrorCauses(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var o apiclient.FleetErrorOptions
	c, code, ok := parseCLICall(prog, "errors causes", fleetErrorsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		bindFleetErrorFilters(fs, &o)
	})
	if !ok {
		return code
	}
	list, err := c.client.ListErrorCauses(context.Background(), o)
	if err != nil {
		return c.fail(fmt.Errorf("list error causes: %w", err))
	}
	return c.render(list, func() {
		if list.Incomplete {
			_, _ = fmt.Fprintln(stdout, "some deploys or repositories could not be read, causes may be missing")
		}
		if list.Truncated {
			_, _ = fmt.Fprintln(stdout, "only the newest errors were grouped, narrow the filters")
		}
		if len(list.Causes) == 0 {
			_, _ = fmt.Fprintln(stdout, "no shared cause found, see: errors list")
			return
		}
		for _, cause := range list.Causes {
			_, _ = fmt.Fprintf(stdout, "%s  %s\n  %d errors, %d events, apps: %s\n", cause.ID, safeTerminalText(cause.Reason),
				len(cause.Issues), cause.Events, strings.Join(cause.Apps, ", "))
			if rb := cause.Rollback; rb != nil {
				_, _ = fmt.Fprintf(stdout, "  release before this deploy: %s (%s releases list, then %s apps rollback %s --release <id>)\n",
					rb.PreviousLabel, prog, prog, rb.App)
			}
		}
	})
}

func runFleetErrorsSet(prog, verb, status string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var o apiclient.FleetErrorOptions
	var cause string
	var dryRun, yes bool
	c, code, ok := parseCLICall(prog, "errors "+verb, fleetErrorsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		bindFleetErrorFilters(fs, &o)
		fs.StringVar(&cause, "cause", "", "cause id from errors causes")
		fs.BoolVar(&dryRun, "dry-run", false, "show what would change and change nothing")
		fs.BoolVar(&yes, "yes", false, "apply the change")
	})
	if !ok {
		return code
	}
	if cause == "" {
		return c.invalid("--cause is required, see: %s errors causes", prog)
	}
	ctx := context.Background()
	list, err := c.client.ListErrorCauses(ctx, o)
	if err != nil {
		return c.fail(fmt.Errorf("list error causes: %w", err))
	}
	req := apiclient.ErrorStatusRequest{Status: status, DryRun: dryRun || !yes}
	for _, found := range list.Causes {
		if found.ID != cause {
			continue
		}
		for _, i := range found.Issues {
			req.Items = append(req.Items, apiclient.ErrorStatusItem{App: i.App, Fingerprint: i.Fingerprint, Seen: i.Status})
		}
	}
	if len(req.Items) == 0 {
		return c.invalid("cause %s changed or is gone, run %s errors causes again", cause, prog)
	}
	res, err := setFleetErrorStatusInChunks(ctx, c.client, req, list.MaxChange)
	// A later part can fail after earlier ones applied, so the results print first.
	failed := err
	left := 0
	code = c.render(res, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tFINGERPRINT\tFROM\tTO\tRESULT\tTITLE")
		for _, i := range res.Results {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", i.App, i.Fingerprint, i.From, i.To, i.State, safeTerminalText(i.Title))
		}
		_ = tw.Flush()
	})
	if code != exitOK {
		return code
	}
	if failed != nil {
		return c.fail(fmt.Errorf("%s cause %s: %w", verb, cause, failed))
	}
	for _, i := range res.Results {
		if i.State != "done" && i.State != "unchanged" && i.State != "would" {
			left++
		}
	}
	if !dryRun && !yes {
		return c.invalid("nothing changed, pass --yes to apply")
	}
	if left > 0 {
		_, _ = fmt.Fprintf(stderr, "%d errors were not changed\n", left)
		return exitCheckFailed
	}
	return exitOK
}

// setFleetErrorStatusInChunks sends a change larger than the server's limit in parts.
func setFleetErrorStatusInChunks(ctx context.Context, client *apiclient.Client, req apiclient.ErrorStatusRequest, size int) (apiclient.ErrorStatusResponse, error) {
	if size <= 0 {
		size = len(req.Items)
	}
	out := apiclient.ErrorStatusResponse{DryRun: req.DryRun}
	for chunk := range slices.Chunk(req.Items, size) {
		part := req
		part.Items = chunk
		res, err := client.SetFleetErrorStatus(ctx, part)
		if err != nil {
			sent := len(out.Results)
			for _, it := range req.Items[sent:] {
				out.Results = append(out.Results, apiclient.ErrorStatusResult{
					App: it.App, Fingerprint: it.Fingerprint, From: it.Seen, To: cmp.Or(it.To, req.Status), State: "failed",
				})
			}
			return out, fmt.Errorf("after %d errors: %w", sent, err)
		}
		out.Results = append(out.Results, res.Results...)
		out.Undo = append(out.Undo, res.Undo...)
	}
	return out, nil
}
