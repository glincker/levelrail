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

func runCloudflareWorkers(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: fac7e1ec67a3
	return dispatchSub(prog, "cloudflare workers", cloudflareWorkersUsage, cloudflareWorkersCommands(false), args, stdout, stderr, lookupEnv)
}

func runCloudflarePages(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return dispatchSub(prog, "cloudflare pages", cloudflareWorkersUsage, cloudflareWorkersCommands(true), args, stdout, stderr, lookupEnv)
}

func cloudflareWorkersUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare workers list
  %[1]s cloudflare workers deployments NAME
  %[1]s cloudflare workers rollback NAME --to DEPLOYMENT_ID [--dry-run] [--otp CODE]
  %[1]s cloudflare pages list
  %[1]s cloudflare pages deployments PROJECT [--env production|preview]
  %[1]s cloudflare pages rollback PROJECT --to DEPLOYMENT_ID [--dry-run] [--otp CODE]

A rollback is critical and needs --otp (a dry run needs none). It answers already_active when the target is live
and deployment_not_found for an unknown id. Routes and custom domains are read only here.
`, prog)
}

type cloudflareWorkersFlags struct {
	to, env, otp string
	dry          bool
}

// cloudflareWorkersCommands builds the verbs for Workers scripts, or for Pages projects when pages is true.
func cloudflareWorkersCommands(pages bool) map[string]apiCmd {
	var f cloudflareWorkersFlags
	kind := "workers"
	if pages {
		kind = "pages"
	}
	return map[string]apiCmd{
		"list": {label: "cloudflare " + kind + " list", usage: cloudflareWorkersUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareWorkers(ctx)
				return out, func(w io.Writer) { printCloudflareWorkers(w, out, pages) }, err
			}},
		"deployments": {label: "cloudflare " + kind + " deployments", usage: cloudflareWorkersUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				if pages {
					fs.StringVar(&f.env, "env", "", "production or preview, both by default")
				}
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				var out apiclient.CloudflareDeployments
				var err error
				if pages {
					out, err = c.ListCloudflarePagesDeployments(ctx, pos[0], f.env)
				} else {
					out, err = c.ListCloudflareWorkerDeployments(ctx, pos[0])
				}
				return out, func(w io.Writer) { printCloudflareDeployments(w, out, pages) }, err
			}},
		"rollback": {label: "cloudflare " + kind + " rollback", usage: cloudflareWorkersUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.to, "to", "", "deployment id to roll back to")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed for a rollback")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if f.to == "" {
					return nil, nil, errors.New("--to DEPLOYMENT_ID is required")
				}
				ctx = apiclient.WithStepUpOTP(ctx, f.otp)
				var out map[string]any
				var err error
				if pages {
					out, err = c.RollbackCloudflarePages(ctx, pos[0], f.to, f.dry)
				} else {
					out, err = c.RollbackCloudflareWorker(ctx, pos[0], f.to, f.dry)
				}
				return out, func(w io.Writer) { printR2Done(w, f.dry, "roll back to "+f.to+" on", pos[0]) }, stepUpHint(err)
			}},
	}
}

func printCloudflareWorkers(w io.Writer, l apiclient.CloudflareWorkersList, pages bool) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	if pages {
		_, _ = fmt.Fprintln(tw, "PROJECT\tBRANCH\tDOMAINS\tLATEST\tSTATUS")
		for _, p := range l.Pages {
			latest, status := "-", "-"
			if p.Latest != nil {
				latest, status = p.Latest.ID, orDash(p.Latest.Status)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\n", p.Name, orDash(p.ProductionBranch), len(p.Domains), latest, status)
		}
	} else {
		_, _ = fmt.Fprintln(tw, "SCRIPT\tMODIFIED\tROUTES\tDOMAINS\tLATEST")
		for _, s := range l.Workers {
			latest := "-"
			if s.Latest != nil {
				latest = s.Latest.ID
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%s\n", s.Name, orDash(s.ModifiedAt), len(s.Routes), len(s.CustomDomains), latest)
		}
	}
	_ = tw.Flush()
	if s := l.Sources["cloudflare"]; s != "" && s != "ok" {
		_, _ = fmt.Fprintf(w, "source cloudflare: %s\n", s)
	}
}

func printCloudflareDeployments(w io.Writer, l apiclient.CloudflareDeployments, pages bool) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tCREATED\tBY\tMESSAGE\tACTIVE")
	for _, d := range l.Deployments {
		by := d.Author
		if pages {
			by = d.Env + "/" + d.Branch
		}
		active := ""
		if d.Active {
			active = "active"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", d.ID, d.CreatedAt, orDash(by), orDash(flattenCell(d.Message)), orDash(active))
	}
	_ = tw.Flush()
}
