package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runCloudflareTunnels(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ba04a2e7371a
	if len(args) > 0 {
		switch args[0] {
		case "hostnames":
			return dispatchSub(prog, "cloudflare tunnels hostnames", cloudflareTunnelsUsage, cloudflareTunnelHostnameCommands(), args[1:], stdout, stderr, lookupEnv)
		}
	}
	return dispatchSub(prog, "cloudflare tunnels", cloudflareTunnelsUsage, cloudflareTunnelCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareTunnelsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare tunnels list                                  tunnels with status, connectors and hostnames
  %[1]s cloudflare tunnels create NAME [--dry-run]               create a tunnel and print its connector commands once
  %[1]s cloudflare tunnels run ID --otp CODE                     print the connector commands again (they carry the token)
  %[1]s cloudflare tunnels run-here ID [--replace] --otp CODE     run it on this server's connector (root), the token stays there
  %[1]s cloudflare tunnels delete ID [--force] [--dry-run] --otp CODE   delete a tunnel and its Levelrail CNAMEs
  %[1]s cloudflare tunnels hostnames set ID --route HOST=SERVICE [--route ...] [--no-cname] [--dry-run] [--otp CODE]
  %[1]s cloudflare tunnels status ID                             live status and connectors

hostnames set replaces the whole route list: routes you leave out are removed (that needs --otp). Add a path as HOST/PATH=SERVICE.
Only tunnels Levelrail created can be changed. Delete refuses while a connector is up unless --force.
`, prog)
}

type cloudflareTunnelFlags struct {
	routes                      stringList
	otp                         string
	force, dry, noName, replace bool
}

func cloudflareTunnelCommands() map[string]apiCmd {
	var f cloudflareTunnelFlags
	return map[string]apiCmd{
		"list": {label: "cloudflare tunnels list", usage: cloudflareTunnelsUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareTunnels(ctx)
				return out, func(w io.Writer) { printCloudflareTunnels(w, out) }, err
			}},
		"create": {label: "cloudflare tunnels create", usage: cloudflareTunnelsUsage, args: 1,
			setup: func(fs *flag.FlagSet) { fs.BoolVar(&f.dry, "dry-run", false, "print the plan and create nothing") },
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.CreateCloudflareTunnel(ctx, pos[0], f.dry)
				return out, func(w io.Writer) {
					if f.dry {
						_, _ = fmt.Fprintf(w, "create tunnel %s (dry run, nothing changed)\n", pos[0])
						return
					}
					_, _ = fmt.Fprintf(w, "created %s (%s)\n\n", out.Tunnel.Name, out.Tunnel.ID)
					printCloudflareTunnelRun(w, out.Run)
				}, err
			}},
		"run": {label: "cloudflare tunnels run", usage: cloudflareTunnelsUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed to reveal the token")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.CloudflareTunnelRunCommands(apiclient.WithStepUpOTP(ctx, f.otp), pos[0])
				return out, func(w io.Writer) { printCloudflareTunnelRun(w, out) }, stepUpHint(err)
			}},
		"run-here": {label: "cloudflare tunnels run-here", usage: cloudflareTunnelsUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&f.replace, "replace", false, "replace another tunnel this server already runs")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed to start the connector")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.RunCloudflareTunnelHere(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], f.replace)
				return out, func(w io.Writer) {
					_, _ = fmt.Fprintf(w, "tunnel %s now runs on this server\n", out.TunnelID)
				}, stepUpHint(err)
			}},
		"delete": {label: "cloudflare tunnels delete", usage: cloudflareTunnelsUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&f.force, "force", false, "delete even while a connector is up")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and delete nothing")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed to delete")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.DeleteCloudflareTunnel(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], f.force, f.dry)
				return out, func(w io.Writer) {
					if f.dry {
						_, _ = fmt.Fprintf(w, "delete tunnel %s would remove %d CNAME records (dry run, nothing changed)\n", pos[0], len(out.CNAMEs))
						return
					}
					_, _ = fmt.Fprintf(w, "deleted %s, removed %d CNAME records\n", pos[0], len(out.RemovedCNAMEs))
				}, stepUpHint(err)
			}},
		"status": {label: "cloudflare tunnels status", usage: cloudflareTunnelsUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.CloudflareTunnelStatus(ctx, pos[0])
				return out, func(w io.Writer) {
					_, _ = fmt.Fprintf(w, "%s, %d connectors, checked %s\n", out.Status, len(out.Connectors), out.CheckedAt)
					for _, k := range out.Connectors {
						_, _ = fmt.Fprintf(w, "  %s %s %s %s\n", k.ID, orDash(k.Colo), orDash(k.OriginIP), orDash(k.Version))
					}
				}, err
			}},
	}
}

func cloudflareTunnelHostnameCommands() map[string]apiCmd {
	var f cloudflareTunnelFlags
	return map[string]apiCmd{
		"set": {label: "cloudflare tunnels hostnames set", usage: cloudflareTunnelsUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.Var(&f.routes, "route", "HOST=SERVICE or HOST/PATH=SERVICE, repeat for each route")
				fs.BoolVar(&f.noName, "no-cname", false, "do not create or remove DNS records")
				fs.BoolVar(&f.dry, "dry-run", false, "print the diff and change nothing")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed when a route is removed")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				routes, err := parseTunnelRoutes(f.routes)
				if err != nil {
					return nil, nil, err
				}
				req := apiclient.CloudflareTunnelHostnamesRequest{Hostnames: routes, AutoCNAME: !f.noName, DryRun: f.dry}
				out, err := c.SetCloudflareTunnelHostnames(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], req)
				return out, func(w io.Writer) {
					for _, d := range out.Diff {
						_, _ = fmt.Fprintf(w, "  %s %s %s\n", d.Op, d.Hostname, d.Service)
					}
					if f.dry {
						_, _ = fmt.Fprintf(w, "%d changes (dry run, nothing changed)\n", len(out.Diff))
						return
					}
					if out.Tunnel != nil {
						printCloudflareTunnels(w, []apiclient.CloudflareTunnel{*out.Tunnel})
					}
				}, stepUpHint(err)
			}},
	}
}

// parseTunnelRoutes reads HOST[/PATH]=SERVICE flags. The server checks the values.
func parseTunnelRoutes(raw []string) ([]apiclient.CloudflareTunnelRoute, error) {
	if len(raw) == 0 {
		return nil, errors.New("give at least one --route HOST=SERVICE")
	}
	out := make([]apiclient.CloudflareTunnelRoute, 0, len(raw))
	for _, r := range raw {
		left, svc, ok := strings.Cut(r, "=")
		if !ok || left == "" || svc == "" {
			return nil, fmt.Errorf("--route %q must be HOST=SERVICE", r)
		}
		host, path, _ := strings.Cut(left, "/")
		if path != "" {
			path = "/" + path
		}
		out = append(out, apiclient.CloudflareTunnelRoute{Hostname: host, Service: svc, Path: path})
	}
	return out, nil
}

func printCloudflareTunnelRun(w io.Writer, r apiclient.CloudflareTunnelRun) {
	_, _ = fmt.Fprintf(w, "Docker:\n  %s\n\nsystemd host:\n  %s\n\nLevelrail:\n  %s\n", r.Docker, r.Systemd, r.Levelrail)
	if r.ShownOnce {
		_, _ = fmt.Fprintln(w, "\nThese commands carry the connector token and are shown once. Store them safely.")
	}
}

func printCloudflareTunnels(w io.Writer, tunnels []apiclient.CloudflareTunnel) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tCONNECTORS\tHOSTNAMES\tOWNER")
	for _, t := range tunnels {
		owner := "external"
		if t.Managed {
			owner = "levelrail"
		}
		hosts := make([]string, 0, len(t.Hostnames))
		for _, h := range t.Hostnames {
			hosts = append(hosts, h.Hostname)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", t.ID, t.Name, t.Status, len(t.Connectors), orDash(strings.Join(hosts, ",")), owner)
	}
	_ = tw.Flush()
}
