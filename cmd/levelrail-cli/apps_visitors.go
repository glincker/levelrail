package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
)

func runAppsVisitors(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var domain, window, export, out string
	label := "apps visitors"
	usage := fmt.Sprintf("Usage:\n  %s %s <app> [flags]\n\nPrivacy-safe visitor summary from the edge access log: unique visitors (client addresses hashed with a rotating salt, never stored), requests, status classes, top pages and referrers. With the traffic-analytics beta feature on, top pages list page views only and a class split (page, api, asset, bot, prefetch, other) is printed.\n\nFlags:\n  --domain string   only this domain\n  --window string   1h, 24h, 7d or 30d (default 24h); 7d and 30d include stored hourly history\n  --export string   export instead of the summary; only csv is supported\n  --out string      write the export to this file (default stdout)\n%s", prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&domain, "domain", "", "only this domain")
		fs.StringVar(&window, "window", "24h", "1h, 24h, 7d or 30d")
		fs.StringVar(&export, "export", "", "export format (csv)")
		fs.StringVar(&out, "out", "", "write the export to this file")
	})
	if !ok {
		return code
	}
	app, ok := requireOneArg(c.fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	if export != "" {
		if export != "csv" {
			_, _ = fmt.Fprintln(stderr, "--export must be csv")
			return exitUsage
		}
		data, err := c.client.ExportVisitorsCSV(context.Background(), app, domain, window)
		if err != nil {
			return c.fail(fmt.Errorf("export visitors for %q: %w", app, err))
		}
		if out == "" {
			_, _ = stdout.Write(data)
			return exitOK
		}
		if err := os.WriteFile(out, data, 0o600); err != nil {
			return c.fail(fmt.Errorf("write %s: %w", out, err))
		}
		_, _ = fmt.Fprintf(stdout, "wrote %s\n", out)
		return exitOK
	}
	v, err := c.client.GetVisitors(context.Background(), app, domain, window)
	if err != nil {
		return c.fail(fmt.Errorf("get visitors for %q: %w", app, err))
	}
	return c.render(v, func() {
		_, _ = fmt.Fprintf(stdout, "People %d  visits (estimate) %d  requests %d  (2xx %d, 3xx %d, 4xx %d, 5xx %d)  window %s\n", v.Visitors, v.Sessions, v.Requests, v.Status["2xx"], v.Status["3xx"], v.Status["4xx"], v.Status["5xx"], v.Window)
		o := v.Other
		_, _ = fmt.Fprintf(stdout, "Other traffic  bots %d, monitors %d, api %d, assets %d, errors %d\n", o.Bots, o.Monitors, o.API, o.Assets, o.Errors)
		if !v.OldestKept.IsZero() {
			_, _ = fmt.Fprintf(stdout, "data since %s\n", v.OldestKept.UTC().Format("2006-01-02 15:04 UTC"))
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		pages, head := v.TopPaths, "REQUESTS"
		if v.PagesOnly {
			c := v.Classes
			_, _ = fmt.Fprintf(stdout, "classes  page %d, api %d, asset %d, bot %d, prefetch %d, other %d\n", c.Page, c.API, c.Asset, c.Bot, c.Prefetch, c.Other)
			pages, head = v.TopPages, "VIEWS"
			if len(pages) == 0 && v.Requests > 0 {
				_, _ = fmt.Fprintf(stdout, "No page views yet. %d API, asset and bot requests were seen.\n", c.API+c.Asset+c.Bot)
			}
		}
		if len(pages) > 0 {
			_, _ = fmt.Fprintf(tw, "\nPAGE\t%s\n", head)
			for _, p := range pages {
				_, _ = fmt.Fprintf(tw, "%s\t%d\n", p.Label, p.Count)
			}
		}
		if len(v.TopRefs) > 0 {
			_, _ = fmt.Fprintln(tw, "\nREFERRER\tREQUESTS")
			for _, p := range v.TopRefs {
				_, _ = fmt.Fprintf(tw, "%s\t%d\n", p.Label, p.Count)
			}
		}
		_ = tw.Flush()
		_, _ = fmt.Fprintln(stdout, "\nMeasured at the ingress, visitors counted per day")
	})
}
