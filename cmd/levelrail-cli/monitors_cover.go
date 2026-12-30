package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/cutoververify"
)

// monitorNameMax matches the server's monitor name limit.
const monitorNameMax = 120

type coverItem struct {
	Domain  string `json:"domain"`
	URL     string `json:"url,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Command string `json:"command,omitempty"`
	ID      string `json:"id,omitempty"`
}

type coverReport struct {
	DryRun  bool        `json:"dry_run"`
	Missing []coverItem `json:"missing,omitempty"`
	Created []coverItem `json:"created,omitempty"`
	Skipped []coverItem `json:"skipped,omitempty"`
	Failed  []coverItem `json:"failed,omitempty"`
	// Left counts domains not created because the server's monitor limit was reached.
	Left  int    `json:"left,omitempty"`
	Limit string `json:"limit,omitempty"`
}

type coverOptions struct {
	prog      string
	f         monitorFlags
	dryRun    bool
	yes       bool
	probeWait time.Duration
}

func runMonitorsCover(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ebfbeb178e4c
	o := coverOptions{prog: prog}
	c, code, ok := parseCLICall(prog, "monitors cover", monitorsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&o.dryRun, "dry-run", false, "list what would be created and change nothing")
		fs.BoolVar(&o.yes, "yes", false, "create without asking")
		fs.DurationVar(&o.f.interval, "interval", 60*time.Second, "time between checks")
		fs.DurationVar(&o.f.timeout, "timeout", 5*time.Second, "per check timeout")
		fs.BoolVar(&o.f.statusLink, "status-link", false, "open and resolve a status page incident for each monitor")
		fs.DurationVar(&o.probeWait, "probe-timeout", checkAllTimeoutDefault, "time allowed to probe each domain first")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() > 0 {
		return c.invalid("monitors cover takes no arguments")
	}
	ctx := context.Background()
	report, err := planCover(ctx, c.client, o, true)
	if err != nil {
		return c.fail(err)
	}
	report.DryRun = o.dryRun
	if o.dryRun || len(report.Missing) == 0 {
		return c.render(report, func() { printCoverReport(stdout, report) })
	}
	if !o.yes {
		printCoverReport(stderr, report)
		if err := confirmAction(os.Stdin, stderr, fmt.Sprintf("Create %d monitors", len(report.Missing)), false, "--yes"); err != nil {
			return c.fail(err)
		}
		// Create only what was shown and is still missing after the wait.
		now, err := planCover(ctx, c.client, o, false)
		if err != nil {
			return c.fail(err)
		}
		report.Missing = stillMissing(report.Missing, now.Missing)
	}
	if err := createCover(ctx, c.client, o, &report); err != nil {
		printCoverReport(stderr, report)
		return c.fail(err)
	}
	if code := c.render(report, func() { printCoverReport(stdout, report) }); code != exitOK {
		return code
	}
	if len(report.Failed) > 0 || report.Left > 0 {
		return exitCheckFailed
	}
	return exitOK
}

// monitorsError names the switch when the API is off, which the server answers as a bare 404.
func monitorsError(prog, what string, err error) error {
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return fmt.Errorf("monitors are off, turn them on with: %s settings runtime set monitors.enabled true: %w", prog, err)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// coverKey is scheme, host and port, so a hand-made monitor on any path counts.
func coverKey(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", false
	}
	scheme, port := strings.ToLower(u.Scheme), u.Port()
	if port == "" {
		port = "443"
		if scheme == "http" {
			port = "80"
		}
	}
	return scheme + "://" + strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")) + ":" + port, true
}

func planCover(ctx context.Context, client *apiclient.Client, o coverOptions, probe bool) (coverReport, error) {
	var report coverReport
	monitors, err := client.ListMonitors(ctx)
	if err != nil {
		return report, monitorsError(o.prog, "list monitors", err)
	}
	domains, err := client.ListDomains(ctx)
	if err != nil {
		return report, fmt.Errorf("list domains: %w", err)
	}
	covered := map[string]bool{}
	for _, m := range monitors {
		if key, ok := coverKey(m.URL); m.Kind == "http" && ok {
			covered[key] = true
		}
	}
	sort.Slice(domains, func(a, b int) bool { return domains[a].Domain < domains[b].Domain })
	for _, d := range domains {
		item := coverItem{Domain: d.Domain, URL: d.ReachableURL}
		key, hasURL := coverKey(d.ReachableURL)
		switch {
		case hasURL && covered[key]:
			continue
		case d.Preview:
			item.Reason = "preview"
		case d.Automatic:
			item.Reason = "automatic address"
		case strings.Contains(d.Domain, "*"):
			item.Reason = "wildcard"
		case d.MaintenanceEnabled:
			item.Reason = "in maintenance"
		case len(d.Issues) > 0:
			item.Reason = "open issue: " + d.Issues[0].Message
		case !hasURL:
			item.Reason = "not reachable"
			if d.ReachableReason != "" {
				item.Reason += ": " + d.ReachableReason
			}
		case d.HasBasicAuth:
			item.Reason, item.Command = "asks for a password (401)", coverCommand(o.prog, item, http.StatusUnauthorized)
		case probe:
			probeCover(ctx, client, o, &item)
		}
		if item.Reason != "" {
			report.Skipped = append(report.Skipped, item)
			continue
		}
		covered[key] = true
		report.Missing = append(report.Missing, item)
	}
	return report, nil
}

// probeCover sets a skip reason when a new monitor would start out failed.
func probeCover(ctx context.Context, client *apiclient.Client, o coverOptions, item *coverItem) {
	ctx, cancel := context.WithTimeout(ctx, o.probeWait)
	defer cancel()
	rep, err := client.DomainVerify(ctx, strings.ToLower(item.Domain), nil)
	if err != nil {
		item.Reason = "could not check it first: " + err.Error()
		return
	}
	for _, l := range rep.Lines {
		if l.ID != cutoververify.LineResponse || l.Verdict == cutoververify.Pass {
			continue
		}
		var status int
		if _, err := fmt.Sscanf(l.Detail, "status %d", &status); err != nil {
			// A skipped line means the server cannot probe this address, which says nothing about health.
			if l.Verdict == cutoververify.Fail {
				item.Reason = l.Detail
			}
			return
		}
		// A slow answer also warns but the monitor would pass.
		if status >= http.StatusBadRequest {
			item.Reason = fmt.Sprintf("answers %d", status)
			if status < http.StatusInternalServerError {
				item.Command = coverCommand(o.prog, *item, status)
			}
		}
	}
}

func coverCommand(prog string, item coverItem, status int) string {
	return fmt.Sprintf("%s monitors create --name %s --kind http --url %s --expect %d", prog, coverName(item.Domain), item.URL, status)
}

func coverName(domain string) string {
	return domain[:min(len(domain), monitorNameMax)]
}

func stillMissing(shown, now []coverItem) []coverItem {
	current := map[string]bool{}
	for _, i := range now {
		current[i.URL] = true
	}
	var out []coverItem
	for _, i := range shown {
		if current[i.URL] {
			out = append(out, i)
		}
	}
	return out
}

func createCover(ctx context.Context, client *apiclient.Client, o coverOptions, report *coverReport) error {
	missing := report.Missing
	report.Missing = nil
	for n, item := range missing {
		created, err := client.CreateMonitor(ctx, apiclient.Monitor{
			Name: coverName(item.Domain), Kind: "http", URL: item.URL, StatusLink: o.f.statusLink,
			IntervalSeconds: int(o.f.interval / time.Second), TimeoutMS: int(o.f.timeout / time.Millisecond),
		})
		var apiErr *apiError
		switch {
		case err == nil:
			item.ID = created.ID
			report.Created = append(report.Created, item)
		case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict:
			report.Left, report.Limit = len(missing)-n, apiErr.Message
			return nil
		case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest:
			item.Reason = apiErr.Message
			report.Failed = append(report.Failed, item)
		default:
			return fmt.Errorf("create monitor for %s: %w", item.Domain, err)
		}
	}
	return nil
}

func printCoverReport(out io.Writer, r coverReport) {
	if len(r.Missing)+len(r.Created)+len(r.Skipped)+len(r.Failed)+r.Left == 0 {
		_, _ = fmt.Fprintln(out, "every public domain already has an uptime monitor")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RESULT\tDOMAIN\tDETAIL")
	for _, group := range []struct {
		label string
		items []coverItem
	}{{"would create", r.Missing}, {"created", r.Created}, {"skipped", r.Skipped}, {"refused", r.Failed}} {
		for _, i := range group.items {
			detail := i.Reason
			if detail == "" {
				detail = i.URL
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", group.label, i.Domain, detail)
		}
	}
	_ = tw.Flush()
	for _, i := range r.Skipped {
		if i.Command != "" {
			_, _ = fmt.Fprintf(out, "to monitor %s anyway: %s\n", i.Domain, i.Command)
		}
	}
	if r.Left > 0 {
		_, _ = fmt.Fprintf(out, "monitor limit reached (%s): %d domains left without a monitor\n", r.Limit, r.Left)
	}
}
