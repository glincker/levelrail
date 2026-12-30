package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func cloudflareInventoryUsage(prog string) string {
	// ref: d39527702ec6
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare sync [--kinds zones,dns_records,tunnels]   refresh the cached inventory now
  %[1]s cloudflare inventory [--kind K --zone Z --managed-by levelrail|external --drift open|changed|deleted --json]
  %[1]s cloudflare drift list                                 objects changed or removed at Cloudflare
  %[1]s cloudflare drift adopt|ignore|revert <kind> <id> [--dry-run] [--otp <code>]
`, prog)
}

func runCloudflareDrift(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmds := map[string]apiCmd{"list": {label: "cloudflare drift list", usage: cloudflareInventoryUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			out, err := c.ListCloudflareDrift(ctx)
			return out, func(w io.Writer) {
				for _, it := range out {
					_, _ = fmt.Fprintf(w, "%s %s %s (%s)\n", it.Kind, it.CFID, it.Name, it.DriftState)
					for _, d := range it.Diff {
						_, _ = fmt.Fprintf(w, "  %s: %v -> %v\n", d.Field, d.Before, d.After)
					}
				}
			}, err
		}}}
	for _, action := range []string{"adopt", "ignore", "revert"} {
		var dry bool
		var otp string
		cmds[action] = apiCmd{label: "cloudflare drift " + action, usage: cloudflareInventoryUsage, args: 2,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&dry, "dry-run", false, "print what would happen, change nothing")
				fs.StringVar(&otp, "otp", "", "authenticator code, needed to revert a critical record such as an apex record")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.ResolveCloudflareDrift(apiclient.WithStepUpOTP(ctx, otp), pos[0], pos[1], action, dry)
				err = stepUpHint(err)
				return out, func(w io.Writer) { _, _ = fmt.Fprintln(w, string(out)) }, err
			}}
	}
	return dispatchSub(prog, "cloudflare drift", cloudflareInventoryUsage, cmds, args, stdout, stderr, lookupEnv)
}

func cloudflareInventoryCommands() map[string]apiCmd {
	var kinds string
	var f apiclient.CloudflareInventoryFilter
	return map[string]apiCmd{
		"sync": {label: "cloudflare sync", usage: cloudflareInventoryUsage,
			setup: func(fs *flag.FlagSet) { fs.StringVar(&kinds, "kinds", "", "comma separated kinds, default all") },
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				var ks []string
				if kinds != "" {
					ks = strings.Split(kinds, ",")
				}
				out, err := c.StartCloudflareSync(ctx, ks)
				return out, func(w io.Writer) { _, _ = fmt.Fprintf(w, "sync started: %s\n", out.RunID) }, err
			}},
		"inventory": {label: "cloudflare inventory", usage: cloudflareInventoryUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.Kind, "kind", "", "zones, dns_records or tunnels")
				fs.StringVar(&f.Zone, "zone", "", "zone id")
				fs.StringVar(&f.ManagedBy, "managed-by", "", "levelrail or external")
				fs.StringVar(&f.Drift, "drift", "", "open, changed or deleted")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareInventory(ctx, f)
				return out, func(w io.Writer) {
					tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
					_, _ = fmt.Fprintln(tw, "KIND\tID\tNAME\tMANAGED\tDRIFT\tSYNCED")
					for _, it := range out.Items {
						_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", it.Kind, it.CFID, it.Name, it.ManagedBy, it.DriftState, it.LastSyncedAt.Format(time.RFC3339))
					}
					_ = tw.Flush()
				}, err
			}},
	}
}
