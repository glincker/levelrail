package main

import (
	"context"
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
	if len(args) > 0 && (args[0] == "help") {
		_, _ = fmt.Fprint(stdout, cloudflareActivityUsage(prog))
		return exitOK
	}
	return runAPICmd(prog, cloudflareActivityListCommand(), args, stdout, stderr, lookupEnv)
}

func cloudflareActivityUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare activity [--area dns,tunnels,protect,sync,cloudflare,other] [--actor TEXT] [--since TIME] [--until TIME] [--limit N] [--local] [--csv] [--json]
  %[1]s cloudflare activity show ID

The feed merges Levelrail changes, sync runs and Cloudflare account audit logs, newest first.
Times are RFC3339. --csv prints a spreadsheet export; --local leaves out the Cloudflare audit logs.
`, prog)
}

func cloudflareActivityListCommand() apiCmd {
	var q apiclient.CloudflareActivityQuery
	var csv, local bool
	return apiCmd{label: "cloudflare activity", usage: cloudflareActivityUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&q.Area, "area", "", "comma separated areas: dns, tunnels, protect, sync, cloudflare, other")
			fs.StringVar(&q.Actor, "actor", "", "actor name or email contains this text")
			fs.StringVar(&q.Since, "since", "", "only entries at or after this RFC3339 time")
			fs.StringVar(&q.Until, "until", "", "only entries before this RFC3339 time")
			fs.IntVar(&q.Limit, "limit", 0, "entries to return (server default 50, max 200)")
			fs.BoolVar(&local, "local", false, "leave out the Cloudflare audit logs")
			fs.BoolVar(&csv, "csv", false, "print the export as CSV")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if local {
				q.Source = "local"
			}
			if csv {
				body, err := c.ExportCloudflareActivityCSV(ctx, q)
				return string(body), func(w io.Writer) { _, _ = w.Write(body) }, err
			}
			out, err := c.ListCloudflareActivity(ctx, q)
			return out, func(w io.Writer) { printCloudflareActivity(w, out) }, err
		}}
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
	_, _ = fmt.Fprintln(tw, "AT\tAREA\tACTION\tACTOR\tTARGET\tSTATUS\tID")
	for _, it := range l.Items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", it.At, it.Area, it.Action, orDash(it.Actor.Name), orDash(it.Target), it.Status, it.ID)
	}
	_ = tw.Flush()
	for k, v := range l.Sources {
		if v != "ok" {
			_, _ = fmt.Fprintf(w, "source %s: %s\n", k, v)
		}
	}
	if l.NextCursor != "" {
		_, _ = fmt.Fprintf(w, "more entries exist, narrow with --since or raise --limit\n")
	}
}

func printCloudflareActivityDetail(w io.Writer, d apiclient.CloudflareActivityDetail) {
	it := d.Item
	_, _ = fmt.Fprintf(w, "id:      %s\nat:      %s\narea:    %s\naction:  %s\nactor:   %s (%s)\ntarget:  %s\nstatus:  %s\nsource:  %s\nsummary: %s\n", it.ID, it.At, it.Area, it.Action, orDash(it.Actor.Name), it.Actor.Kind, orDash(it.Target), it.Status, it.Source, it.Summary)
	keys := make([]string, 0, len(d.Detail))
	for k := range d.Detail {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		_, _ = fmt.Fprintf(w, "  %s: %v\n", k, d.Detail[k])
	}
}
