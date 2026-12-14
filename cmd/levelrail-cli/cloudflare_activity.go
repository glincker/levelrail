package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runCloudflareActivity(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: eeb5334fc20b
	if len(args) > 0 && args[0] == "show" {
		return runAPICmd(prog, cloudflareActivityShowCommand(), args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 && args[0] == "filters" {
		return dispatchSub(prog, "cloudflare activity filters", cloudflareActivityUsage, cloudflareActivityFilterCommands(), args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 && (args[0] == "help") {
		_, _ = fmt.Fprint(stdout, cloudflareActivityUsage(prog))
		return exitOK
	}
	return runAPICmd(prog, cloudflareActivityListCommand(), args, stdout, stderr, lookupEnv)
}

func cloudflareActivityUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare activity [--zone ID] [--action TEXT] [--by TEXT] [--result ok|failed|partial] [--since TIME] [--until TIME] [--area LIST] [--limit N] [--local] [--export csv|ndjson] [--json]
  %[1]s cloudflare activity show ID
  %[1]s cloudflare activity filters list
  %[1]s cloudflare activity filters save NAME [--zone ID] [--action TEXT] [--by TEXT] [--result R] [--since-days N]
  %[1]s cloudflare activity filters delete ID

The feed merges Levelrail changes, sync runs and Cloudflare account audit logs, newest first.
Times are RFC3339. --export prints a csv or ndjson file body; --local leaves out the Cloudflare audit logs.
The by column and --by filter need edge.write; without it the column is blank. Saved filters are yours alone.
`, prog)
}

func cloudflareActivityListCommand() apiCmd {
	var q apiclient.CloudflareActivityQuery
	var export string
	var local bool
	return apiCmd{label: "cloudflare activity", usage: cloudflareActivityUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&q.Area, "area", "", "comma separated areas: dns, tunnels, protect, sync, cloudflare, other")
			fs.StringVar(&q.Zone, "zone", "", "only entries for this zone id")
			fs.StringVar(&q.Action, "action", "", "action contains this text")
			fs.StringVar(&q.By, "by", "", "actor name or email contains this text (needs edge.write)")
			fs.StringVar(&q.Result, "result", "", "ok, failed or partial")
			fs.StringVar(&q.Since, "since", "", "only entries at or after this RFC3339 time")
			fs.StringVar(&q.Until, "until", "", "only entries before this RFC3339 time")
			fs.IntVar(&q.Limit, "limit", 0, "entries to return (server default 50, capped by cloudflare.activity_page_max)")
			fs.BoolVar(&local, "local", false, "leave out the Cloudflare audit logs")
			fs.StringVar(&export, "export", "", "print the export as csv or ndjson")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if local {
				q.Source = "local"
			}
			if export != "" {
				if export != "csv" && export != "ndjson" {
					return nil, nil, errors.New("--export must be csv or ndjson")
				}
				body, err := c.ExportCloudflareActivity(ctx, q, export)
				return string(body), func(w io.Writer) { _, _ = w.Write(body) }, err
			}
			out, err := c.ListCloudflareActivity(ctx, q)
			return out, func(w io.Writer) { printCloudflareActivity(w, out) }, err
		}}
}

func cloudflareActivityFilterCommands() map[string]apiCmd {
	var q apiclient.CloudflareActivitySavedQuery
	return map[string]apiCmd{
		"list": {label: "cloudflare activity filters list", usage: cloudflareActivityUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareActivityFilters(ctx)
				return out, func(w io.Writer) { printCloudflareActivityFilters(w, out) }, err
			}},
		"save": {label: "cloudflare activity filters save", usage: cloudflareActivityUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&q.Zone, "zone", "", "zone id")
				fs.StringVar(&q.Action, "action", "", "action contains this text")
				fs.StringVar(&q.By, "by", "", "actor contains this text")
				fs.StringVar(&q.Result, "result", "", "ok, failed or partial")
				fs.IntVar(&q.SinceDays, "since-days", 0, "only entries from the last N days, 0 for any time")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.SaveCloudflareActivityFilter(ctx, pos[0], q)
				return out, func(w io.Writer) { _, _ = fmt.Fprintf(w, "saved filter %s (%s)\n", out.Name, out.ID) }, err
			}},
		"delete": {label: "cloudflare activity filters delete", usage: cloudflareActivityUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.DeleteCloudflareActivityFilter(ctx, pos[0])
				return map[string]string{"deleted": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintf(w, "deleted filter %s\n", pos[0]) }, err
			}},
	}
}

func printCloudflareActivityFilters(w io.Writer, rows []apiclient.CloudflareActivitySavedFilter) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tZONE\tACTION\tBY\tRESULT\tDAYS")
	for _, f := range rows {
		q := f.Query
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d\n", f.ID, f.Name, orDash(q.Zone), orDash(q.Action), orDash(q.By), orDash(q.Result), q.SinceDays)
	}
	_ = tw.Flush()
}

func cloudflareActivityShowCommand() apiCmd {
	return apiCmd{label: "cloudflare activity show", usage: cloudflareActivityUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			out, err := c.GetCloudflareActivity(ctx, pos[0])
			return out, func(w io.Writer) { printCloudflareActivityDetail(w, out) }, err
		}}
}

func printCloudflareActivity(w io.Writer, l apiclient.CloudflareActivityList) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "AT\tAREA\tACTION\tBY\tTARGET\tRESULT\tID")
	for _, it := range l.Items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", it.At, it.Area, it.Action, orDash(it.By), orDash(it.Target), it.Result, it.ID)
	}
	_ = tw.Flush()
	for k, v := range l.Sources {
		if v != "ok" {
			_, _ = fmt.Fprintf(w, "source %s: %s\n", k, v)
		}
	}
	if l.NextCursor != nil {
		_, _ = fmt.Fprintf(w, "more entries exist, narrow with --since or raise --limit\n")
	}
}

func printCloudflareActivityDetail(w io.Writer, d apiclient.CloudflareActivityDetail) {
	it := d.Item
	_, _ = fmt.Fprintf(w, "id:      %s\nat:      %s\narea:    %s\naction:  %s\nby:      %s\ntarget:  %s\nresult:  %s\nsource:  %s\nsummary: %s\n", it.ID, it.At, it.Area, it.Action, orDash(it.By), orDash(it.Target), it.Result, it.Source, it.Summary)
	keys := make([]string, 0, len(d.Detail))
	for k := range d.Detail {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		_, _ = fmt.Fprintf(w, "  %s: %v\n", k, d.Detail[k])
	}
}
