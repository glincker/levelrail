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
	"github.com/glincker/levelrail/internal/dohub"
)

func runDigitalOcean(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c3c9cc1b725d
	if len(args) > 0 {
		switch args[0] {
		case "droplet":
			return dispatchSub(prog, "digitalocean droplet", digitalOceanUsage, digitalOceanDropletCommands(), args[1:], stdout, stderr, lookupEnv)
		case "firewall":
			return dispatchSub(prog, "digitalocean firewall", digitalOceanUsage, digitalOceanFirewallCommands(), args[1:], stdout, stderr, lookupEnv)
		case "record":
			return dispatchSub(prog, "digitalocean record", digitalOceanUsage, digitalOceanRecordCommands(), args[1:], stdout, stderr, lookupEnv)
		case "action":
			return dispatchSub(prog, "digitalocean action", digitalOceanUsage, digitalOceanActionCommands(), args[1:], stdout, stderr, lookupEnv)
		}
	}
	return dispatchSub(prog, "digitalocean", digitalOceanUsage, digitalOceanCommands(), args, stdout, stderr, lookupEnv)
}

func digitalOceanUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s digitalocean connect --token-file FILE|-   store a DigitalOcean API token (a read-only token is enough) and check what it can read
  %[1]s digitalocean status                        connection and the last token check
  %[1]s digitalocean recheck                       re-check the stored token
  %[1]s digitalocean disconnect                    delete the stored token
  %[1]s digitalocean inventory --kind K [--domain D] [--limit N] [--offset N]   droplets, regions, sizes, domains, domain_records, volumes, firewalls, load_balancers or kubernetes_clusters
  %[1]s digitalocean droplet power_on|reboot|shutdown ID [--dry-run]          start, restart or gracefully stop a droplet
  %[1]s digitalocean droplet power_cycle|power_off ID [--dry-run] [--otp CODE]   hard power change (step-up)
  %[1]s digitalocean droplet snapshot ID --name N [--dry-run]                 snapshot a droplet
  %[1]s digitalocean droplet tags ID --tag T [--clear] [--dry-run] [--otp CODE]   replace the droplet tags (step-up when a firewall tag is removed)
  %[1]s digitalocean firewall rules-set ID --file F|- [--dry-run] [--otp CODE]    replace rules (step-up when rules are removed)
  %[1]s digitalocean record create DOMAIN --type T --name N --data D [--ttl N] [--dry-run]
  %[1]s digitalocean record update DOMAIN ID [--type T] [--name N] [--data D] [--ttl N] [--dry-run] [--otp CODE]
  %[1]s digitalocean record delete DOMAIN ID [--dry-run] [--otp CODE]        delete a DNS record (step-up)
  %[1]s digitalocean action get ID                 status of an action a write started

Reading needs a token with the Read scope. The write verbs need Read and Write. Writes that start an action answer its id: poll it with action get.
Create the token in the DigitalOcean control panel: %[2]s
`, prog, dohub.TokensURL)
}

func digitalOceanCommands() map[string]apiCmd {
	var allowNarrower bool
	var tokenFile, kind, domain string
	var limit, offset int
	return map[string]apiCmd{
		"connect": {label: "digitalocean connect", usage: digitalOceanUsage,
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
				token, err := dohub.NormalizeToken(raw)
				if err != nil {
					return nil, nil, err
				}
				out, err := c.ConnectDigitalOceanHub(ctx, token, allowNarrower)
				return out, func(w io.Writer) { printDigitalOceanStatus(w, out) }, err
			}},
		"status": {label: "digitalocean status", usage: digitalOceanUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.GetDigitalOceanHub(ctx)
				return out, func(w io.Writer) { printDigitalOceanStatus(w, out) }, err
			}},
		"recheck": {label: "digitalocean recheck", usage: digitalOceanUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.RecheckDigitalOceanHub(ctx)
				return out, func(w io.Writer) { printDigitalOceanStatus(w, out) }, err
			}},
		"disconnect": {label: "digitalocean disconnect", usage: digitalOceanUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				err := c.DisconnectDigitalOceanHub(ctx)
				return map[string]bool{"connected": false}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "digitalocean disconnected") }, err
			}},
		"inventory": {label: "digitalocean inventory", usage: digitalOceanUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&kind, "kind", "droplets", "droplets, regions, sizes, domains, domain_records, volumes, firewalls, load_balancers or kubernetes_clusters")
				fs.StringVar(&domain, "domain", "", "the domain, required for --kind domain_records")
				fs.IntVar(&limit, "limit", 0, "rows per page (0 uses the server default)")
				fs.IntVar(&offset, "offset", 0, "rows to skip")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListDigitalOceanInventory(ctx, kind, domain, limit, offset)
				if out.Items == nil {
					out.Items = []apiclient.DigitalOceanItem{}
				}
				return out, func(w io.Writer) { printDigitalOceanInventory(w, out) }, err
			}},
	}
}

func printDigitalOceanStatus(w io.Writer, h apiclient.DigitalOceanHub) {
	if !h.Connected {
		_, _ = fmt.Fprintf(w, "digitalocean is not connected. Create a read-only token at %s and run connect.\n", h.Help.TokenURL)
		return
	}
	state := "unknown"
	if h.Check != nil {
		state = h.Check.Status
	}
	_, _ = fmt.Fprintf(w, "digitalocean connected, token check: %s\n", state)
	if h.Check != nil {
		_, _ = fmt.Fprintf(w, "readable: %s\n", strings.Join(h.Check.Readable, ", "))
		if len(h.Check.Missing) > 0 {
			_, _ = fmt.Fprintf(w, "not readable: %s\n", strings.Join(h.Check.Missing, ", "))
		}
	}
}

func printDigitalOceanInventory(w io.Writer, p apiclient.DigitalOceanInventoryPage) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tREGION\tTAGS")
	for _, it := range p.Items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", it.ID, orDash(it.Name), orDash(it.Status), orDash(it.Region), orDash(strings.Join(it.Tags, ",")))
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(w, "%d of %d %s\n", len(p.Items), p.Total, p.Kind)
}
