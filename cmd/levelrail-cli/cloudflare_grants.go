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

func runCloudflareGrants(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 347b66cfc908
	return dispatchSub(prog, "cloudflare grants", cloudflareGrantsUsage, cloudflareGrantCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareGrantsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare grants list [--team ID] [--scope SCOPE]
  %[1]s cloudflare grants add --team ID --scope SCOPE --action NAME [--action ...] [--expires TIME] [--dry-run]
  %[1]s cloudflare grants update ID [--action NAME ...] [--expires TIME]
  %[1]s cloudflare grants remove ID
  %[1]s cloudflare grants me                 your effective Cloudflare access

Scopes: account, zone:ID, zone:ID/area:dns|edge, account/area:tunnels|workers|r2|access.
Token management and registrar stay root only. A grant never holds more than the person granting it.
`, prog)
}

type cloudflareGrantFlags struct {
	team, scope, expires string
	actions              stringList
	dry                  bool
}

func cloudflareGrantCommands() map[string]apiCmd {
	var f cloudflareGrantFlags
	return map[string]apiCmd{
		"list": {label: "cloudflare grants list", usage: cloudflareGrantsUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.team, "team", "", "only this team")
				fs.StringVar(&f.scope, "scope", "", "only this scope")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareGrants(ctx, f.team, f.scope)
				return out, func(w io.Writer) {
					tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
					_, _ = fmt.Fprintln(tw, "ID\tTEAM\tSCOPE\tACTIONS\tEXPIRES")
					for _, g := range out.Grants {
						exp := "never"
						if g.ExpiresAt != nil {
							exp = *g.ExpiresAt
						}
						_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", g.ID, g.TeamName, g.Scope, strings.Join(g.Actions, ","), exp)
					}
					_ = tw.Flush()
				}, err
			}},
		"add": {label: "cloudflare grants add", usage: cloudflareGrantsUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.team, "team", "", "team id")
				fs.StringVar(&f.scope, "scope", "", "scope to grant on")
				fs.Var(&f.actions, "action", "action name, repeat for each")
				fs.StringVar(&f.expires, "expires", "", "RFC 3339 expiry, empty for none")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and create nothing")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.CreateCloudflareGrant(ctx, apiclient.CloudflareGrantRequest{TeamID: f.team, Scope: f.scope, Actions: f.actions, ExpiresAt: f.expires, DryRun: f.dry})
				return out, func(w io.Writer) {
					if f.dry {
						_, _ = fmt.Fprintf(w, "grant %s on %s (dry run, nothing changed)\n", strings.Join(f.actions, ","), f.scope)
						return
					}
					_, _ = fmt.Fprintf(w, "granted %s on %s\n", strings.Join(f.actions, ","), f.scope)
				}, err
			}},
		"update": {label: "cloudflare grants update", usage: cloudflareGrantsUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.Var(&f.actions, "action", "replacement action list, repeat for each")
				fs.StringVar(&f.expires, "expires", "", "new RFC 3339 expiry")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				body := map[string]any{}
				if len(f.actions) > 0 {
					body["actions"] = []string(f.actions)
				}
				if f.expires != "" {
					if _, err := time.Parse(time.RFC3339, f.expires); err != nil {
						return nil, nil, fmt.Errorf("--expires must be RFC 3339: %w", err)
					}
					body["expires_at"] = f.expires
				}
				out, err := c.UpdateCloudflareGrant(ctx, pos[0], body)
				return out, func(w io.Writer) { _, _ = fmt.Fprintf(w, "updated %s\n", pos[0]) }, err
			}},
		"remove": {label: "cloudflare grants remove", usage: cloudflareGrantsUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.DeleteCloudflareGrant(ctx, pos[0])
				return map[string]string{"removed": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintf(w, "removed %s\n", pos[0]) }, err
			}},
		"me": {label: "cloudflare grants me", usage: cloudflareGrantsUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.CloudflareGrantsMe(ctx)
				return out, func(w io.Writer) {
					if out.Root {
						_, _ = fmt.Fprintln(w, "root: full Cloudflare access")
						return
					}
					for _, e := range out.Effective {
						_, _ = fmt.Fprintf(w, "%s: %s\n", e.Scope, strings.Join(e.Actions, ", "))
					}
					if len(out.Effective) == 0 {
						_, _ = fmt.Fprintln(w, "no Cloudflare grants")
					}
				}, err
			}},
	}
}
