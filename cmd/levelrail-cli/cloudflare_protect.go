package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runCloudflareProtect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 11141a81edf7
	return dispatchSub(prog, "cloudflare protect", cloudflareProtectUsage, cloudflareProtectCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareProtectUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare protect status [--app NAME] [--json]   how the dashboard or an app is exposed, findings and a 0 to 100 score
  %[1]s cloudflare protect plan --hostname H --zone Z [--email E ...] [--email-domain D ...] [--idp ID ...] [--app NAME] [--json]
                                                          list the steps that would put it behind a tunnel and Access (changes nothing)

The access rule needs at least one --email, --email-domain or --idp. Omit --app to protect the dashboard.
`, prog)
}

func cloudflareProtectCommands() map[string]apiCmd {
	var app, hostname, zone string
	var emails, domains, idps stringList
	return map[string]apiCmd{
		"status": {label: "cloudflare protect status", usage: cloudflareProtectUsage,
			setup: func(fs *flag.FlagSet) { fs.StringVar(&app, "app", "", "app name; omit for the dashboard") },
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.GetCloudflareProtectStatus(ctx, app)
				return out, func(w io.Writer) { printCloudflareProtectStatus(w, out) }, err
			}},
		"plan": {label: "cloudflare protect plan", usage: cloudflareProtectUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&app, "app", "", "app name; omit for the dashboard")
				fs.StringVar(&hostname, "hostname", "", "public hostname to protect, for example panel.example.com")
				fs.StringVar(&zone, "zone", "", "Cloudflare zone of the hostname")
				fs.Var(&emails, "email", "email allowed to sign in (repeatable)")
				fs.Var(&domains, "email-domain", "email domain allowed to sign in (repeatable)")
				fs.Var(&idps, "idp", "identity provider id allowed to sign in (repeatable)")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if hostname == "" || zone == "" {
					return nil, nil, errors.New("--hostname and --zone are required")
				}
				req := apiclient.CloudflareProtectPlanRequest{Target: "dashboard", App: app, Hostname: hostname, Zone: zone,
					Access: apiclient.CloudflareProtectAccess{Emails: emails, EmailDomains: domains, IDPIDs: idps}}
				if app != "" {
					req.Target = "app"
				}
				out, err := c.PlanCloudflareProtect(ctx, req)
				return out, func(w io.Writer) { printCloudflareProtectPlan(w, out) }, err
			}},
	}
}

func printCloudflareProtectStatus(w io.Writer, s apiclient.CloudflareProtectStatus) {
	host := "-"
	if s.Hostname != nil {
		host = *s.Hostname
	}
	ports := "none"
	if len(s.Exposure.PublicPorts) > 0 {
		p := make([]string, len(s.Exposure.PublicPorts))
		for i, n := range s.Exposure.PublicPorts {
			p[i] = fmt.Sprint(n)
		}
		ports = strings.Join(p, ",")
	}
	_, _ = fmt.Fprintf(w, "%s %s  score %d/100\n", s.Target, host, s.Score)
	_, _ = fmt.Fprintf(w, "  public ports: %s  tunnel: %t  access: %t  tls: %s\n", ports, s.Exposure.BehindTunnel, s.Exposure.BehindAccess, s.Exposure.TLS)
	for _, f := range s.Findings {
		_, _ = fmt.Fprintf(w, "  [%s] %s: %s\n", f.Severity, f.Title, f.Detail)
	}
}

func printCloudflareProtectPlan(w io.Writer, p apiclient.CloudflareProtectPlan) {
	_, _ = fmt.Fprintf(w, "plan %s (changes nothing yet; reverts %d minutes after the ports close unless confirmed)\n", p.PlanID, p.RevertMinutes)
	for i, s := range p.Steps {
		mark := ""
		if s.Critical {
			mark = " (critical)"
		}
		_, _ = fmt.Fprintf(w, "  %d. %s%s\n     %s\n", i+1, s.Title, mark, s.Detail)
	}
	if len(p.BypassPaths) > 0 {
		_, _ = fmt.Fprintf(w, "  bypass paths: %s\n", strings.Join(p.BypassPaths, ", "))
	}
	_, _ = fmt.Fprintf(w, "  service token: %s\n", p.ServiceToken.Name)
}
