package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runCloudflareCache(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: a265540fea6e
	return dispatchSub(prog, "cloudflare cache", cloudflareCacheUsage, cloudflareCacheCommands(), args, stdout, stderr, lookupEnv)
}

func runCloudflareAnalytics(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return dispatchSub(prog, "cloudflare analytics", cloudflareCacheUsage, cloudflareAnalyticsCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareCacheUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare cache status ZONE_ID
  %[1]s cloudflare cache purge ZONE_ID (--url U ... | --tag T ... | --host H ... | --prefix P ... | --everything) [--dry-run] [--otp CODE]
  %[1]s cloudflare cache dev-mode ZONE_ID on|off [--dry-run]
  %[1]s cloudflare analytics show ZONE_ID [--since TIME] [--until TIME] [--step hour|day]

A purge names exactly one kind. Purging everything, or a large number of URLs or tags, is critical and needs --otp
(a dry run needs none). Development mode switches itself off after three hours. Analytics default to the last day.
`, prog)
}

type cloudflareCacheFlags struct {
	urls, tags, hosts, prefixes multiFlag
	everything, dry             bool
	otp                         string
	since, until, step          string
}

func cloudflareCacheCommands() map[string]apiCmd {
	var f cloudflareCacheFlags
	return map[string]apiCmd{
		"status": {label: "cloudflare cache status", usage: cloudflareCacheUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.GetCloudflareCache(ctx, pos[0])
				return out, func(w io.Writer) { printCloudflareCache(w, out) }, err
			}},
		"purge": {label: "cloudflare cache purge", usage: cloudflareCacheUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.Var(&f.urls, "url", "full URL to purge, repeatable")
				fs.Var(&f.tags, "tag", "cache tag to purge, repeatable")
				fs.Var(&f.hosts, "host", "hostname to purge, repeatable")
				fs.Var(&f.prefixes, "prefix", "URL prefix to purge, repeatable")
				fs.BoolVar(&f.everything, "everything", false, "purge the whole zone cache")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed for a critical purge")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				ctx = apiclient.WithStepUpOTP(ctx, f.otp)
				out, err := c.PurgeCloudflareCache(ctx, pos[0], apiclient.CloudflarePurgeRequest{URLs: f.urls, Tags: f.tags, Hosts: f.hosts, Prefixes: f.prefixes,
					Everything: f.everything, DryRun: f.dry})
				return out, func(w io.Writer) { printR2Done(w, f.dry, "purge the cache of", pos[0]) }, stepUpHint(err)
			}},
		"dev-mode": {label: "cloudflare cache dev-mode", usage: cloudflareCacheUsage, args: 2,
			setup: func(fs *flag.FlagSet) { fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing") },
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if pos[1] != "on" && pos[1] != "off" {
					return nil, nil, errors.New("the second argument must be on or off")
				}
				out, err := c.SetCloudflareDevMode(ctx, pos[0], pos[1] == "on", f.dry)
				return out, func(w io.Writer) { printR2Done(w, f.dry, "turn development mode "+pos[1]+" on", pos[0]) }, err
			}},
	}
}

func cloudflareAnalyticsCommands() map[string]apiCmd {
	var f cloudflareCacheFlags
	return map[string]apiCmd{
		"show": {label: "cloudflare analytics show", usage: cloudflareCacheUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.since, "since", "", "start, an RFC 3339 time or a date")
				fs.StringVar(&f.until, "until", "", "end, an RFC 3339 time or a date")
				fs.StringVar(&f.step, "step", "", "hour or day, chosen by the server when empty")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.GetCloudflareAnalytics(ctx, pos[0], f.since, f.until, f.step)
				return out, func(w io.Writer) { printCloudflareAnalytics(w, out) }, err
			}},
	}
}

func printCloudflareCache(w io.Writer, s apiclient.CloudflareCacheStatus) {
	dev := "off"
	if s.DevelopmentMode.On {
		dev = "on"
		if s.DevelopmentMode.ExpiresAt != nil {
			dev += " until " + *s.DevelopmentMode.ExpiresAt
		}
	}
	_, _ = fmt.Fprintf(w, "zone %s\ncache level %s, browser ttl %ds, development mode %s, always online %t, tiered cache %t\n",
		s.ZoneID, orDash(s.CacheLevel), s.BrowserTTL, dev, s.AlwaysOnline, s.TieredCache)
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "AT\tBY\tKIND\tCOUNT\tSOURCE")
	for _, p := range s.RecentPurges {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\n", p.At, orDash(p.By), p.Kind, p.Count, p.Source)
	}
	_ = tw.Flush()
}

func printCloudflareAnalytics(w io.Writer, a apiclient.CloudflareAnalytics) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "TIME\tREQUESTS\tCACHED\tBYTES\tTHREATS\t4XX\t5XX")
	for _, p := range a.Series {
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%d\t%d\n", p.T, p.Requests, p.CachedRequests, p.Bytes, p.Threats, p.Status4xx, p.Status5xx)
	}
	t := a.Totals
	_, _ = fmt.Fprintf(tw, "total (%s)\t%d\t%d\t%d\t%d\t%d\t%d\n", a.Range.Step, t.Requests, t.CachedRequests, t.Bytes, t.Threats, t.Status4xx, t.Status5xx)
	_ = tw.Flush()
}
