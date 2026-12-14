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

  %[1]s cloudflare protect apply --plan ID [--dry-run] [--otp CODE]
                                                          apply a plan: tunnel, DNS and Access; reverts on its own unless confirmed from the new hostname
  %[1]s cloudflare protect rollouts [--json]              recent rollouts with their steps and states
  %[1]s cloudflare protect close-ports --rollout ID [--dry-run] [--otp CODE]
                                                          after confirming, close the open ports (prints host commands when it cannot do it live)
  %[1]s cloudflare protect rollback [--rollout ID]        undo a rollout; needs no code, defaults to the active one

The access rule needs at least one --email, --email-domain or --idp. Omit --app to protect the dashboard.
All of these also work as "%[1]s hub cloudflare protect ...".

Break glass: rollback works when the public hostname is locked out. Run it on the host against the local listener,
for example --api-url http://127.0.0.1:8080 (or set %[2]s) with a root token.
`, prog, apiURLEnvHelp)
}

func cloudflareProtectCommands() map[string]apiCmd {
	var app, hostname, zone, planID, rolloutID, otp string
	var dryRun bool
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
		"apply": {label: "cloudflare protect apply", usage: cloudflareProtectUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&planID, "plan", "", "plan id from protect plan")
				fs.BoolVar(&dryRun, "dry-run", false, "show the rollout that would be created, change nothing")
				fs.StringVar(&otp, "otp", "", "authenticator code, needed to apply")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if planID == "" {
					return nil, nil, errors.New("--plan is required")
				}
				out, err := c.ApplyCloudflareProtect(apiclient.WithStepUpOTP(ctx, otp), planID, dryRun)
				return out, func(w io.Writer) { printCloudflareProtectRollout(w, out) }, protectStepUpHint(err)
			}},
		"rollback": {label: "cloudflare protect rollback", usage: cloudflareProtectUsage,
			setup: func(fs *flag.FlagSet) { fs.StringVar(&rolloutID, "rollout", "", "rollout id; omit for the active one") },
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.RollbackCloudflareProtect(ctx, rolloutID)
				return out, func(w io.Writer) { printCloudflareProtectRollout(w, out) }, err
			}},
		"rollouts": {label: "cloudflare protect rollouts", usage: cloudflareProtectUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareProtectRollouts(ctx)
				return out, func(w io.Writer) {
					for _, ro := range out.Items {
						printCloudflareProtectRollout(w, ro)
					}
				}, err
			}},
		"close-ports": {label: "cloudflare protect close-ports", usage: cloudflareProtectUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&rolloutID, "rollout", "", "rollout id")
				fs.BoolVar(&dryRun, "dry-run", false, "show the commands and change nothing")
				fs.StringVar(&otp, "otp", "", "authenticator code, needed to close ports")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if rolloutID == "" {
					return nil, nil, errors.New("--rollout is required")
				}
				out, err := c.ClosePortsCloudflareProtect(apiclient.WithStepUpOTP(ctx, otp), rolloutID, dryRun)
				return out, func(w io.Writer) {
					printCloudflareProtectRollout(w, out.CloudflareProtectRollout)
					for _, cmd := range out.Commands {
						_, _ = fmt.Fprintf(w, "  run on the host: %s\n", cmd)
					}
				}, protectStepUpHint(err)
			}},
	}
}

func protectStepUpHint(err error) error {
	if err != nil && strings.Contains(err.Error(), "step_up_required") {
		return fmt.Errorf("%w (this change is critical: rerun with --otp <authenticator code>)", err)
	}
	return err
}

func printCloudflareProtectRollout(w io.Writer, r apiclient.CloudflareProtectRollout) {
	exp := ""
	if r.ExpiresAt != nil {
		exp = "  reverts at " + *r.ExpiresAt + " unless confirmed"
	}
	_, _ = fmt.Fprintf(w, "rollout %s  %s  %s%s\n", r.ID, r.State, r.Hostname, exp)
	for _, s := range r.Steps {
		line := fmt.Sprintf("  %-14s %s", s.ID, s.Status)
		if s.Error != "" {
			line += ": " + s.Error
		}
		_, _ = fmt.Fprintln(w, line)
	}
	if r.ServiceTokenSecret != "" {
		_, _ = fmt.Fprintf(w, "  service token secret (shown once): %s\n", r.ServiceTokenSecret)
	}
	if r.State == "pending_verify" {
		_, _ = fmt.Fprintf(w, "  confirm by opening https://%s and signing in\n", r.ConfirmHost)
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
