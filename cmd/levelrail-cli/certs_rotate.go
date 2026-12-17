package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const certsRotateUsage = `Usage:
  %[1]s certs rotate plan [selection] [flags]
  %[1]s certs rotate apply [selection] [--dry-run] [--continue-on-error] [--confirm-lost-hosts] [flags]
  %[1]s certs rotate status <job> [flags]

Replace many certificates at once, for a leaked key or a distrusted CA. Plan shows what each
certificate needs and which hosts are at risk. Apply runs it one certificate at a time with the
handshake check and automatic rollback of each. Needs the root ability. Keys are read from files only.
`

const certsRotateFlags = `
Selection (several add up):
  --library id           library certificate id, repeatable
  --domain host          host name, repeatable
  --issuer text          every certificate whose issuer contains text, or whose chain holds this CA fingerprint
  --key-fingerprint hex  every certificate using this public key (SHA-256)
  --all                  every certificate this server serves
`

type certsRotateOpts struct {
	library, domains                 stringList
	issuer, keyFP, certFile, keyFile string
	all, dryRun, cont, confirm, wait bool
}

func (o certsRotateOpts) selection() apiclient.TLSRotateSelection {
	return apiclient.TLSRotateSelection{Library: o.library, Domains: o.domains, Issuer: o.issuer, KeyFingerprint: o.keyFP, All: o.all}
}

func runCertsRotate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6a90d2f1c7e3
	if len(args) == 0 {
		_, _ = fmt.Fprintf(stderr, certsRotateUsage, prog)
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "plan", "apply", "status":
	default:
		_, _ = fmt.Fprintf(stderr, certsRotateUsage, prog)
		return exitUsage
	}
	var o certsRotateOpts
	usage := fmt.Sprintf(certsRotateUsage, prog) + certsRotateFlags +
		"\nApply flags:\n  --dry-run              show the plan and change nothing\n  --continue-on-error    keep going after a certificate fails (default: stop)\n" +
		"  --confirm-lost-hosts   go ahead even though some hosts stop being served\n  --cert-file, --key-file  new certificate and key for one --library id\n  --wait                 follow the job until it ends\n" + commonFlagsHelp
	c, code, ok := parseCLICall(prog, "certs rotate "+verb, usage, args[1:], stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		if verb == "status" {
			return
		}
		fs.Var(&o.library, "library", "library certificate id, repeatable")
		fs.Var(&o.domains, "domain", "host name, repeatable")
		fs.StringVar(&o.issuer, "issuer", "", "issuer name or CA fingerprint")
		fs.StringVar(&o.keyFP, "key-fingerprint", "", "public key SHA-256")
		fs.BoolVar(&o.all, "all", false, "every certificate")
		if verb == "apply" {
			fs.BoolVar(&o.dryRun, "dry-run", false, "show the plan and change nothing")
			fs.BoolVar(&o.cont, "continue-on-error", false, "keep going after a failure")
			fs.BoolVar(&o.confirm, "confirm-lost-hosts", false, "accept hosts that stop being served")
			fs.StringVar(&o.certFile, "cert-file", "", "new certificate for one --library id")
			fs.StringVar(&o.keyFile, "key-file", "", "new private key file for one --library id")
			fs.BoolVar(&o.wait, "wait", false, "follow the job until it ends")
		}
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	switch verb {
	case "status":
		if c.fs.NArg() != 1 {
			return c.invalid("certs rotate status needs one <job>")
		}
		job, err := c.client.GetTLSRotateJob(ctx, c.fs.Arg(0))
		if err != nil {
			return c.fail(fmt.Errorf("rotation status: %w", err))
		}
		return c.render(job, func() { printRotateJob(c.stdout, job) })
	case "plan":
		return certsRotatePlan(ctx, c, o, nil)
	}
	return certsRotateApply(ctx, c, o)
}

func certsRotatePlan(ctx context.Context, c cliCall, o certsRotateOpts, uploads []string) int {
	plan, err := c.client.PlanTLSRotate(ctx, apiclient.TLSRotatePlanRequest{TLSRotateSelection: o.selection(), Uploads: uploads})
	if err != nil {
		return c.fail(fmt.Errorf("rotation plan: %w", err))
	}
	return c.render(plan, func() {
		for _, it := range plan.Items {
			_, _ = fmt.Fprintf(c.stdout, "%-18s %-8s %s  (%s)\n", it.Action, it.Risk, it.Name, strings.Join(it.Hosts, ", "))
		}
		_, _ = fmt.Fprintf(c.stdout, "%d certificates, %d need a new file or a CA signature, %d hosts at risk\n",
			plan.Summary.Total, plan.Summary.Pending, len(plan.Summary.HostsAtRisk))
	})
}

func certsRotateApply(ctx context.Context, c cliCall, o certsRotateOpts) int {
	req := apiclient.TLSRotateApplyRequest{TLSRotateSelection: o.selection(), ContinueOnError: o.cont, ConfirmLostHosts: o.confirm}
	if o.certFile != "" || o.keyFile != "" {
		if len(o.library) != 1 || o.certFile == "" || o.keyFile == "" {
			return c.invalid("--cert-file and --key-file need each other and exactly one --library")
		}
		cert, err := os.ReadFile(o.certFile)
		if err != nil {
			return c.fail(fmt.Errorf("read --cert-file: %w", err))
		}
		key, err := os.ReadFile(o.keyFile)
		if err != nil {
			return c.fail(fmt.Errorf("read --key-file: %w", err))
		}
		req.Replacements = map[string]apiclient.TLSRotateReplacement{o.library[0]: {Cert: string(cert), Key: string(key)}}
	}
	if o.dryRun {
		var uploads []string
		for id := range req.Replacements {
			uploads = append(uploads, id)
		}
		return certsRotatePlan(ctx, c, o, uploads)
	}
	job, err := c.client.ApplyTLSRotate(ctx, req)
	if err != nil {
		return c.fail(fmt.Errorf("rotation apply: %w", err))
	}
	for o.wait && job.Status == "running" {
		time.Sleep(time.Second)
		if job, err = c.client.GetTLSRotateJob(ctx, job.ID); err != nil {
			return c.fail(fmt.Errorf("rotation status: %w", err))
		}
	}
	rc := c.render(job, func() { printRotateJob(c.stdout, job) })
	if rc == exitOK && job.Status == "failed" {
		return exitAPIError
	}
	return rc
}

func printRotateJob(w io.Writer, job apiclient.TLSRotateJob) {
	_, _ = fmt.Fprintf(w, "job %s: %s\n", job.ID, job.Status)
	for _, it := range job.Items {
		line := fmt.Sprintf("%-11s %-18s %s", it.Status, it.Action, it.Name)
		if it.Detail != "" {
			line += "  " + it.Detail
		}
		_, _ = fmt.Fprintln(w, line)
	}
}
