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

func runCloudflareAccess(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0051e85b88ef
	return dispatchSub(prog, "cloudflare access", cloudflareAccessUsage, cloudflareAccessCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareAccessUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare access list
  %[1]s cloudflare access add DOMAIN (--email A,B | --email-domain D | --idp ID) [--name NAME] [--session 24h] [--dry-run]
  %[1]s cloudflare access update ID [--name NAME] [--session 24h] [--email A,B] [--email-domain D] [--idp ID] [--force] [--dry-run] [--otp CODE]
  %[1]s cloudflare access remove ID [--force] [--dry-run] [--otp CODE]

The rule must name emails, email domains or identity providers; everyone is refused. update replaces the whole rule when any rule flag is given.
Adding anyone to the rule, and remove, are critical and need --otp (a dry run needs none). Applications Levelrail did not create need --force.
`, prog)
}

type cloudflareAccessFlags struct {
	name, session, otp, emails, domains, idps string
	force, dry                                bool
}

func (f *cloudflareAccessFlags) rule() apiclient.CloudflareAccessRule {
	split := func(s string) []string {
		out := []string{}
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return apiclient.CloudflareAccessRule{Emails: split(f.emails), EmailDomains: split(f.domains), IDPIDs: split(f.idps)}
}

func cloudflareAccessCommands() map[string]apiCmd {
	var f cloudflareAccessFlags
	ruleFlags := func(fs *flag.FlagSet) {
		fs.StringVar(&f.emails, "email", "", "comma separated emails allowed in")
		fs.StringVar(&f.domains, "email-domain", "", "comma separated email domains allowed in")
		fs.StringVar(&f.idps, "idp", "", "comma separated identity provider ids allowed in")
		fs.StringVar(&f.name, "name", "", "application name")
		fs.StringVar(&f.session, "session", "", "session length from 15m to 720h")
		fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
	}
	return map[string]apiCmd{
		"list": {label: "cloudflare access list", usage: cloudflareAccessUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareAccessApps(ctx)
				return out, func(w io.Writer) { printCloudflareAccess(w, out) }, err
			}},
		"add": {label: "cloudflare access add", usage: cloudflareAccessUsage, args: 1, setup: ruleFlags,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.CreateCloudflareAccessApp(ctx, apiclient.CloudflareAccessCreateRequest{Domain: pos[0], Name: f.name, SessionDuration: f.session, Rule: f.rule(), DryRun: f.dry})
				return out, func(w io.Writer) { printAccessDone(w, f.dry, "protect", pos[0]) }, err
			}},
		"update": {label: "cloudflare access update", usage: cloudflareAccessUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				ruleFlags(fs)
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed when the rule widens")
				fs.BoolVar(&f.force, "force", false, "change an application Levelrail did not create")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				req := apiclient.CloudflareAccessPatchRequest{Force: f.force, DryRun: f.dry}
				if f.name != "" {
					req.Name = &f.name
				}
				if f.session != "" {
					req.SessionDuration = &f.session
				}
				if f.emails != "" || f.domains != "" || f.idps != "" {
					r := f.rule()
					req.Rule = &r
				}
				if req.Name == nil && req.SessionDuration == nil && req.Rule == nil {
					return nil, nil, errors.New("give --name, --session or a rule flag")
				}
				out, err := c.UpdateCloudflareAccessApp(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], req)
				return out, func(w io.Writer) { printAccessDone(w, f.dry, "update", pos[0]) }, stepUpHint(err)
			}},
		"remove": {label: "cloudflare access remove", usage: cloudflareAccessUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&f.force, "force", false, "remove an application Levelrail did not create")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed for critical changes")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.DeleteCloudflareAccessApp(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], f.force, f.dry)
				return out, func(w io.Writer) { printAccessDone(w, f.dry, "remove", pos[0]) }, stepUpHint(err)
			}},
	}
}

func printAccessDone(w io.Writer, dry bool, verb, id string) {
	if dry {
		_, _ = fmt.Fprintf(w, "would %s %s (dry run, nothing changed)\n", verb, id)
		return
	}
	_, _ = fmt.Fprintf(w, "done: %s %s\n", verb, id)
}

func printCloudflareAccess(w io.Writer, l apiclient.CloudflareAccessList) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tDOMAIN\tTYPE\tSESSION\tMANAGED\tWHO")
	for _, a := range l.Apps {
		var who []string
		for _, p := range a.Policies {
			if p.Decision != "allow" {
				continue
			}
			who = append(who, p.Include.Emails...)
			who = append(who, p.Include.EmailDomains...)
			if p.Include.Everyone {
				who = append(who, "everyone")
			}
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%t\t%s\n", a.ID, a.Domain, a.Type, a.SessionDuration, a.LevelrailManaged, orDash(strings.Join(who, ",")))
	}
	_ = tw.Flush()
	if s := l.Sources["cloudflare"]; s != "" && s != "ok" {
		_, _ = fmt.Fprintf(w, "source cloudflare: %s\n", s)
	}
}
