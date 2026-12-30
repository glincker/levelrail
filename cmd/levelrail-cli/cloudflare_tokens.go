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

func runCloudflareTokens(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 235f64ba8fd6
	return dispatchSub(prog, "cloudflare tokens", cloudflareTokensUsage, cloudflareTokensCommands(), args, stdout, stderr, lookupEnv)
}

func runCloudflareRegistrar(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return dispatchSub(prog, "cloudflare registrar", cloudflareTokensUsage, cloudflareRegistrarCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareTokensUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare tokens list
  %[1]s cloudflare tokens mint --name N --group G ... --resource account|zone/ID ... [--ttl-days D] [--dry-run] [--otp CODE]
  %[1]s cloudflare tokens revoke ID [--dry-run] [--otp CODE]
  %[1]s cloudflare registrar list
  %[1]s cloudflare registrar set DOMAIN [--auto-renew on|off] [--locked on|off] [--dry-run] [--otp CODE]

Root only (beta). Minting and revoking are critical and need --otp (a dry run needs none). A minted value is printed once
on stdout and is never stored. Turning auto renew off or unlocking a domain is critical too. Transfers are not supported.
`, prog)
}

type cloudflareTokenFlags struct {
	name        string
	groups, res multiFlag
	ttl         int
	dry         bool
	otp         string
	autoRenew   string
	locked      string
}

func cfOnOff(v string) (*bool, error) {
	switch v {
	case "":
		return nil, nil
	case "on":
		b := true
		return &b, nil
	case "off":
		b := false
		return &b, nil
	}
	return nil, errors.New("the value must be on or off")
}

func cloudflareTokensCommands() map[string]apiCmd {
	var f cloudflareTokenFlags
	return map[string]apiCmd{
		"list": {label: "cloudflare tokens list", usage: cloudflareTokensUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareTokens(ctx)
				return out, func(w io.Writer) { printCloudflareTokens(w, out) }, err
			}},
		"mint": {label: "cloudflare tokens mint", usage: cloudflareTokensUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.name, "name", "", "token name")
				fs.Var(&f.groups, "group", "permission group name, repeatable")
				fs.Var(&f.res, "resource", "account or zone/ID, repeatable")
				fs.IntVar(&f.ttl, "ttl-days", 0, "lifetime in days, the server default when 0")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed for a real mint")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				ctx = apiclient.WithStepUpOTP(ctx, f.otp)
				out, err := c.MintCloudflareToken(ctx, apiclient.CloudflareMintRequest{Name: f.name, PermissionGroups: f.groups, Resources: f.res, TTLDays: f.ttl, DryRun: f.dry})
				return out, func(w io.Writer) { printCloudflareMint(w, f.dry, out) }, stepUpHint(err)
			}},
		"revoke": {label: "cloudflare tokens revoke", usage: cloudflareTokensUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed to revoke")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				ctx = apiclient.WithStepUpOTP(ctx, f.otp)
				out, err := c.RevokeCloudflareToken(ctx, pos[0])
				return out, func(w io.Writer) { printR2Done(w, false, "revoke token", pos[0]) }, stepUpHint(err)
			}},
	}
}

func cloudflareRegistrarCommands() map[string]apiCmd {
	var f cloudflareTokenFlags
	return map[string]apiCmd{
		"list": {label: "cloudflare registrar list", usage: cloudflareTokensUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareRegistrar(ctx)
				return out, func(w io.Writer) { printCloudflareRegistrar(w, out) }, err
			}},
		"set": {label: "cloudflare registrar set", usage: cloudflareTokensUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.autoRenew, "auto-renew", "", "on or off")
				fs.StringVar(&f.locked, "locked", "", "on or off")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed when turning auto renew off or unlocking")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				ar, err := cfOnOff(f.autoRenew)
				if err != nil {
					return nil, nil, err
				}
				lk, err := cfOnOff(f.locked)
				if err != nil {
					return nil, nil, err
				}
				ctx = apiclient.WithStepUpOTP(ctx, f.otp)
				out, err := c.UpdateCloudflareRegistrar(ctx, pos[0], ar, lk, f.dry)
				return out, func(w io.Writer) { printR2Done(w, f.dry, "update the registration of", pos[0]) }, stepUpHint(err)
			}},
	}
}

func printCloudflareTokens(w io.Writer, l apiclient.CloudflareTokenList) {
	h := l.HubToken
	_, _ = fmt.Fprintf(w, "hub token %s (%s), status %s, expires %s\n", orDash(h.Name), orDash(h.ID), orDash(h.Status), strPtrOrNever(h.ExpiresAt))
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tEXPIRES\tISSUED BY LEVELRAIL")
	for _, t := range l.Tokens {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%t\n", t.ID, t.Name, t.Status, strPtrOrNever(t.ExpiresAt), t.IssuedByLevelrail)
	}
	_ = tw.Flush()
}

func printCloudflareMint(w io.Writer, dry bool, out map[string]any) {
	if dry {
		_, _ = fmt.Fprintln(w, "dry run, nothing was created")
		return
	}
	tok, _ := out["token"].(map[string]any)
	val, _ := tok["value"].(string)
	// The value is shown once and cannot be fetched again.
	_, _ = fmt.Fprintln(w, val)
}

func printCloudflareRegistrar(w io.Writer, l apiclient.CloudflareRegistrarList) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "DOMAIN\tEXPIRES\tAUTO RENEW\tLOCKED\tPRIVACY\tSTATUS\tZONE")
	for _, d := range l.Domains {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%t\t%t\t%t\t%s\t%s\n", d.Name, d.ExpiresAt, d.AutoRenew, d.Locked, d.Privacy, orDash(d.Status), strPtrOrNever(d.ZoneID))
	}
	_ = tw.Flush()
}

func strPtrOrNever(s *string) string {
	if s == nil || *s == "" {
		return "-"
	}
	return *s
}
