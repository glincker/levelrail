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
	"github.com/glincker/levelrail/internal/cloudflarehub"
)

func runCloudflareAccounts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c4462afe3a3c
	return dispatchSub(prog, "cloudflare accounts", cloudflareAccountsUsage, cloudflareAccountCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareAccountsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare accounts list                              connected accounts and their zones
  %[1]s cloudflare accounts add --token-file FILE|- [--name NAME]   connect one more account, nothing is replaced
  %[1]s cloudflare accounts rename ID NAME
  %[1]s cloudflare accounts remove ID                         delete the account's stored token

Root only. DNS records, tunnels and certificates use the account that holds the domain's zone.
The other cloudflare commands use the primary account, the first one connected.
`, prog)
}

func cloudflareAccountCommands() map[string]apiCmd {
	var name, tokenFile string
	return map[string]apiCmd{
		"list": {label: "cloudflare accounts list", usage: cloudflareAccountsUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareAccounts(ctx)
				return out, func(w io.Writer) { printCloudflareAccounts(w, out.Accounts) }, err
			}},
		"add": {label: "cloudflare accounts add", usage: cloudflareAccountsUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&name, "name", "", "name for the account, a free default when empty")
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
				token, err := cloudflarehub.NormalizeToken(raw)
				if err != nil {
					return nil, nil, err
				}
				out, err := c.AddCloudflareAccount(ctx, name, token)
				return out, func(w io.Writer) { _, _ = fmt.Fprintf(w, "connected %s (%s)\n", out.Name, out.ID) }, err
			}},
		"rename": {label: "cloudflare accounts rename", usage: cloudflareAccountsUsage, args: 2,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.RenameCloudflareAccount(ctx, pos[0], pos[1])
				return out, func(w io.Writer) { _, _ = fmt.Fprintf(w, "renamed %s to %s\n", pos[0], pos[1]) }, err
			}},
		"remove": {label: "cloudflare accounts remove", usage: cloudflareAccountsUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.RemoveCloudflareAccount(ctx, pos[0])
				return map[string]string{"removed": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintf(w, "removed %s\n", pos[0]) }, err
			}},
	}
}

func printCloudflareAccounts(w io.Writer, accounts []apiclient.CloudflareAccount) {
	if len(accounts) == 0 {
		_, _ = fmt.Fprintln(w, "no Cloudflare account is connected")
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tPRIMARY\tSTATUS\tZONES")
	for _, a := range accounts {
		status := "unknown"
		if a.Check != nil {
			status = orDash(a.Check.Status)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%t\t%s\t%s\n", a.ID, a.Name, a.Primary, status, orDash(strings.Join(a.Zones, ", ")))
	}
	_ = tw.Flush()
}
