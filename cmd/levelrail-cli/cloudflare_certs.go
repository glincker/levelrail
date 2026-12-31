package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runCloudflareCerts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 3ab4b8ea457c
	return dispatchSub(prog, "cloudflare certs", cloudflareCertsUsage, cloudflareCertCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareCertsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare certs list [--zone ZONE_ID]
  %[1]s cloudflare certs issue --zone ZONE_ID --host NAME [--host ...] --app APP --domain DOMAIN [--key-type ecc|rsa] [--days N] [--dry-run] [--otp CODE]
  %[1]s cloudflare certs revoke ID [--force] [--dry-run] [--otp CODE]
  %[1]s cloudflare certs ssl-mode ZONE_ID off|flexible|full|strict [--force] [--dry-run] [--otp CODE]

Zones are given by their 32 character id. Issue signs an origin certificate at Cloudflare and installs it on one domain;
the private key stays in Levelrail. Revoke and ssl-mode are critical and need --otp (a dry run needs none).
Revoke answers cert_in_use while the certificate is installed; ssl-mode strict answers origin_not_ready when a proxied hostname has no origin certificate. --force overrides both.
`, prog)
}

type cloudflareCertFlags struct {
	zone, app, domain, keyType, otp string
	hosts                           stringList
	days                            int
	force, dry                      bool
}

func cloudflareCertCommands() map[string]apiCmd {
	var f cloudflareCertFlags
	otpFlag := func(fs *flag.FlagSet) {
		fs.StringVar(&f.otp, "otp", "", "authenticator code, needed for critical changes")
		fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
	}
	return map[string]apiCmd{
		"list": {label: "cloudflare certs list", usage: cloudflareCertsUsage,
			setup: func(fs *flag.FlagSet) { fs.StringVar(&f.zone, "zone", "", "only this zone id") },
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareCertificates(ctx, f.zone)
				return out, func(w io.Writer) { printCloudflareCerts(w, out) }, err
			}},
		"issue": {label: "cloudflare certs issue", usage: cloudflareCertsUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.zone, "zone", "", "zone id")
				fs.Var(&f.hosts, "host", "hostname the certificate covers, repeat for each")
				fs.StringVar(&f.app, "app", "", "app to install on")
				fs.StringVar(&f.domain, "domain", "", "domain of the app to install on")
				fs.StringVar(&f.keyType, "key-type", "", "ecc (default) or rsa")
				fs.IntVar(&f.days, "days", 0, "validity in days: 7, 30, 90, 365 (default), 730, 1095 or 5475")
				otpFlag(fs)
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				req := apiclient.CloudflareIssueOriginRequest{ZoneID: f.zone, Hosts: f.hosts, KeyType: f.keyType, ValidityDays: f.days, DryRun: f.dry,
					Install: &apiclient.CloudflareCertInstall{App: f.app, Domain: f.domain}}
				out, err := c.IssueCloudflareOriginCert(apiclient.WithStepUpOTP(ctx, f.otp), req)
				return out, func(w io.Writer) {
					if f.dry {
						_, _ = fmt.Fprintf(w, "would issue a certificate for %s and install it on %s (dry run, nothing changed)\n", strings.Join(f.hosts, ", "), f.domain)
						return
					}
					_, _ = fmt.Fprintf(w, "issued and installed on %s\n", f.domain)
				}, stepUpHint(err)
			}},
		"revoke": {label: "cloudflare certs revoke", usage: cloudflareCertsUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&f.force, "force", false, "revoke even while the certificate is installed")
				otpFlag(fs)
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.RevokeCloudflareOriginCert(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], f.force, f.dry)
				return out, func(w io.Writer) {
					if f.dry {
						_, _ = fmt.Fprintf(w, "would revoke %s (dry run, nothing changed)\n", pos[0])
						return
					}
					_, _ = fmt.Fprintf(w, "revoked %s\n", pos[0])
				}, stepUpHint(err)
			}},
		"ssl-mode": {label: "cloudflare certs ssl-mode", usage: cloudflareCertsUsage, args: 2,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&f.force, "force", false, "set strict even when a proxied hostname has no origin certificate")
				otpFlag(fs)
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.SetCloudflareSSLMode(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], pos[1], f.force, f.dry)
				return out, func(w io.Writer) {
					if f.dry {
						_, _ = fmt.Fprintf(w, "would set %s to %s (dry run, nothing changed)\n", pos[0], pos[1])
						return
					}
					_, _ = fmt.Fprintf(w, "set %s to %s\n", pos[0], pos[1])
				}, stepUpHint(err)
			}},
	}
}

func printCloudflareCerts(w io.Writer, l apiclient.CloudflareCertList) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ZONE\tSSL\tKIND\tID\tHOSTS\tEXPIRES\tINSTALLED")
	for _, z := range l.Zones {
		for _, e := range z.Edge {
			_, _ = fmt.Fprintf(tw, "%s\t%s\tedge %s\t%s\t%s\t%s\t-\n", orDash(z.Zone), orDash(z.SSLMode), e.Type, e.ID, strings.Join(e.Hosts, ","), orDash(e.ExpiresAt))
		}
		for _, o := range z.Origin {
			var on []string
			for _, in := range o.Installed {
				on = append(on, in.Domain)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\torigin %s\t%s\t%s\t%s\t%s\n", orDash(z.Zone), orDash(z.SSLMode), o.KeyType, o.ID, strings.Join(o.Hosts, ","), orDash(o.ExpiresAt), orDash(strings.Join(on, ",")))
		}
	}
	_ = tw.Flush()
	if s := l.Sources["cloudflare"]; s != "" && s != "ok" {
		_, _ = fmt.Fprintf(w, "source cloudflare: %s\n", s)
	}
}
