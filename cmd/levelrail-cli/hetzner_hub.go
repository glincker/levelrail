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
	"github.com/glincker/levelrail/internal/hetznerhub"
)

func runHetzner(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1a72b22fd033
	if len(args) > 0 {
		switch args[0] {
		case "server":
			return dispatchSub(prog, "hetzner server", hetznerUsage, hetznerServerCommands(), args[1:], stdout, stderr, lookupEnv)
		case "firewall":
			return dispatchSub(prog, "hetzner firewall", hetznerUsage, hetznerFirewallCommands(), args[1:], stdout, stderr, lookupEnv)
		case "action":
			return dispatchSub(prog, "hetzner action", hetznerUsage, hetznerActionCommands(), args[1:], stdout, stderr, lookupEnv)
		}
	}
	return dispatchSub(prog, "hetzner", hetznerUsage, hetznerCommands(), args, stdout, stderr, lookupEnv)
}

func hetznerUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s hetzner connect --token-file FILE|-   store a Hetzner Cloud API token (a read-only token is enough) and check what it can read
  %[1]s hetzner status                        connection and the last token check
  %[1]s hetzner recheck                       re-check the stored token
  %[1]s hetzner disconnect                    delete the stored token
  %[1]s hetzner inventory --kind K [--limit N] [--offset N]   servers, firewalls, volumes, floating_ips or primary_ips
  %[1]s hetzner server poweron|reboot ID [--dry-run]           start or restart a server
  %[1]s hetzner server shutdown ID [--dry-run] [--otp CODE]    graceful shutdown (step-up)
  %[1]s hetzner server labels ID --label k=v [--clear] [--dry-run]   replace the server labels
  %[1]s hetzner server delete ID --confirm NAME [--dry-run] [--otp CODE]   delete a server (step-up)
  %[1]s hetzner firewall rules-set ID --file F|- [--dry-run] [--otp CODE]   replace the rule list (step-up when rules are removed)
  %[1]s hetzner action get ID                                  status of an action a write started

Reading needs a token with the Read permission. The write verbs need Read and Write. Writes answer an action id: poll it with action get.
Create the token in a Hetzner Cloud project: %[2]s
`, prog, hetznerhub.TokensURL)
}

func hetznerCommands() map[string]apiCmd {
	var allowNarrower bool
	var tokenFile, kind string
	var limit, offset int
	return map[string]apiCmd{
		"connect": {label: "hetzner connect", usage: hetznerUsage,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&allowNarrower, "allow-narrower", false, "let a token with fewer rights replace the stored one")
				fs.StringVar(&tokenFile, "token-file", "", "file holding the API token, or - for stdin")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if tokenFile == "" {
					return nil, nil, errors.New("--token-file is required (a file path, or - for stdin)")
				}
				raw, err := readSecretFileOrStdin(tokenFile)
				if err != nil {
					return nil, nil, err
				}
				token, err := hetznerhub.NormalizeToken(raw)
				if err != nil {
					return nil, nil, err
				}
				out, err := c.ConnectHetznerHub(ctx, token, allowNarrower)
				return out, func(w io.Writer) { printHetznerStatus(w, out) }, err
			}},
		"status": {label: "hetzner status", usage: hetznerUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.GetHetznerHub(ctx)
				return out, func(w io.Writer) { printHetznerStatus(w, out) }, err
			}},
		"recheck": {label: "hetzner recheck", usage: hetznerUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.RecheckHetznerHub(ctx)
				return out, func(w io.Writer) { printHetznerStatus(w, out) }, err
			}},
		"disconnect": {label: "hetzner disconnect", usage: hetznerUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				err := c.DisconnectHetznerHub(ctx)
				return map[string]bool{"connected": false}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "hetzner disconnected") }, err
			}},
		"inventory": {label: "hetzner inventory", usage: hetznerUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&kind, "kind", "servers", "servers, firewalls, volumes, floating_ips or primary_ips")
				fs.IntVar(&limit, "limit", 0, "rows per page (0 uses the server default)")
				fs.IntVar(&offset, "offset", 0, "rows to skip")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListHetznerInventory(ctx, kind, limit, offset)
				if out.Items == nil {
					out.Items = []apiclient.HetznerItem{}
				}
				return out, func(w io.Writer) { printHetznerInventory(w, out) }, err
			}},
	}
}

func printHetznerStatus(w io.Writer, h apiclient.HetznerHub) {
	if !h.Connected {
		_, _ = fmt.Fprintf(w, "hetzner is not connected. Create a read-only token at %s and run connect.\n", h.Help.TokenURL)
		return
	}
	state := "unknown"
	if h.Check != nil {
		state = h.Check.Status
	}
	_, _ = fmt.Fprintf(w, "hetzner connected, token check: %s\n", state)
	if h.Check != nil {
		_, _ = fmt.Fprintf(w, "readable: %s\n", strings.Join(h.Check.Readable, ", "))
		if len(h.Check.Missing) > 0 {
			_, _ = fmt.Fprintf(w, "not readable: %s\n", strings.Join(h.Check.Missing, ", "))
		}
	}
}

func printHetznerInventory(w io.Writer, p apiclient.HetznerInventoryPage) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tLOCATION")
	for _, it := range p.Items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.ID, orDash(it.Name), orDash(it.Status), orDash(it.Location))
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(w, "%d of %d %s\n", len(p.Items), p.Total, p.Kind)
}
