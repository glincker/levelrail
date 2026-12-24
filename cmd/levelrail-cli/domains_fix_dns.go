package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	fixMethodTunnel = "tunnel"
	fixMethodRecord = "record"
	dnsConflict     = "conflict"
	dnsUnchanged    = "unchanged"
)

type fixDNSResult struct {
	Method    string                `json:"method"`
	DryRun    bool                  `json:"dry_run"`
	Create    []string              `json:"create"`
	Replaces  []string              `json:"replaces,omitempty"`
	Message   string                `json:"message,omitempty"`
	Published *apiclient.PublishApp `json:"published,omitempty"`
	planHash  string
	GoLive    *goLiveResult `json:"go_live,omitempty"`
}

// fixDNSAutomation limits the run to this name: no www partner or redirect.
func fixDNSAutomation() *apiclient.DomainAutomationOverride {
	// ref: 17515d52b17d
	on, off, www := true, false, "off"
	return &apiclient.DomainAutomationOverride{AutoDNS: &on, AttachWWWCounterpart: &off, WWWPolicy: &www, VerifyAfter: &off}
}

// planFixDNS picks the tunnel when the server advises it and can plan it, else a record.
func planFixDNS(ctx context.Context, client *Client, app, domain string) (fixDNSResult, []string, error) {
	res := fixDNSResult{Create: []string{}}
	pub, err := client.PublishApp(ctx, apiclient.PublishAppRequest{AppID: app, Hostname: domain, DryRun: true})
	if err == nil && !pub.Manual && pub.Advice.Recommended == fixMethodTunnel {
		res.Method, res.planHash = fixMethodTunnel, pub.PlanHash
		for _, c := range pub.Changes {
			if c.ID == "dns_record" && c.Action != "keep" {
				res.Create = append(res.Create, fmt.Sprintf("CNAME %s -> %s", domain, pub.TunnelName))
			}
			if c.Action == "replace" && len(pub.NeedsConfirm) > 0 {
				res.Replaces = append(res.Replaces, c.Detail)
			}
		}
		return res, pub.NeedsConfirm, nil
	}
	out, err := client.PlanGoLive(ctx, app, apiclient.GoLivePlanRequest{Domain: domain, Automation: fixDNSAutomation()})
	if err != nil {
		return res, nil, fmt.Errorf("plan the record: %w", err)
	}
	if len(out.Plans) == 0 || len(out.Plans[0].DNS) == 0 || out.Plans[0].DNS[0].Record == nil {
		msg := "no connected account can create a record for this name"
		if len(out.Plans) > 0 && len(out.Plans[0].DNS) > 0 && out.Plans[0].DNS[0].Message != "" {
			msg = out.Plans[0].DNS[0].Message
		}
		return res, nil, fmt.Errorf("%s", msg)
	}
	d := out.Plans[0].DNS[0]
	res.Method = fixMethodRecord
	if d.Planned == dnsUnchanged {
		res.Message = "the record already exists"
		return res, nil, nil
	}
	res.Create = append(res.Create, fmt.Sprintf("%s %s -> %s", d.Record.Type, domain, d.Record.Value))
	for _, old := range d.Replaced {
		res.Replaces = append(res.Replaces, fmt.Sprintf("%s %s -> %s", old.Type, domain, old.Value))
	}
	if d.Planned == dnsConflict {
		return res, []string{"dns_record"}, nil
	}
	return res, nil, nil
}

func printFixDNS(w io.Writer, res fixDNSResult) {
	for _, old := range res.Replaces {
		_, _ = fmt.Fprintf(w, "now: %s\n", old)
	}
	for _, c := range res.Create {
		_, _ = fmt.Fprintf(w, "new: %s\n", c)
	}
	if res.Message != "" {
		_, _ = fmt.Fprintln(w, res.Message)
	}
}

func runDomainsFixDNS(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains fix-dns", "print the result as JSON to stdout and nothing else", stderr)
	dry := fs.Bool("dry-run", false, "show what would be created without creating it")
	replace := fs.Bool("replace", false, "overwrite a record or route that points elsewhere")
	connector := fs.Bool("replace-connector", false, "switch this server's connector from another tunnel")
	otp := fs.String("otp", "", "one-time code for the step-up check (tunnel only)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains fix-dns <app> <domain> [--dry-run] [--replace] [flags]\n\nCreates the record that points the domain at this server, or publishes it\nthrough the tunnel when the server is not directly reachable.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "domains fix-dns", "an app name and a domain", 2)
	if !ok {
		return exitUsage
	}
	app, domain := rest[0], strings.ToLower(rest[1])
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	res, needs, err := planFixDNS(ctx, client, app, domain)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("fix dns for %q: %w", domain, err))
	}
	res.DryRun = *dry
	switchConnector := slices.Contains(needs, "connector")
	blocked := (len(res.Replaces) > 0 || len(needs) > 0) && !*replace || switchConnector && !*connector
	if *dry || blocked || len(res.Create) == 0 {
		code := writeScheduledTaskResult(stdout, stderr, of, res, func() {
			printFixDNS(stdout, res)
			if blocked {
				hint := "--replace"
				if switchConnector {
					hint += " --replace-connector"
				}
				_, _ = fmt.Fprintf(stdout, "nothing changed. Pass %s to overwrite.\n", hint)
			}
		})
		if code == exitOK && blocked && !*dry {
			return exitAPIError
		}
		return code
	}

	if res.Method == fixMethodTunnel {
		pub, err := client.PublishApp(apiclient.WithStepUpOTP(ctx, *otp), apiclient.PublishAppRequest{AppID: app, Hostname: domain, Overwrite: *replace, ReplaceConnector: *connector, PlanHash: res.planHash})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("publish %q: %w", domain, stepUpHint(err)))
		}
		res.Published = &pub
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			printFixDNS(stdout, res)
			_, _ = fmt.Fprintf(stdout, "published, check: %s\n", orDash(pub.CheckResult))
		})
	}
	run, err := client.RunGoLive(ctx, app, domain, apiclient.GoLiveRequest{DNS: "auto", Replace: *replace, Automation: fixDNSAutomation()})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create the record for %q: %w", domain, err))
	}
	if len(run.DNS) == 0 || !slices.Contains([]string{"created", "updated", dnsUnchanged}, run.DNS[0].DNS) {
		msg := "no record was written"
		if len(run.DNS) > 0 && run.DNS[0].Message != "" {
			msg = run.DNS[0].Message
		}
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create the record for %q: %s", domain, msg))
	}
	res.GoLive = &run
	if !jsonOut {
		printFixDNS(stdout, res)
	}
	// Verified the same way go-live --wait does, so the status updates by itself.
	run, err = waitGoLive(ctx, client, run, resolveWaitOptions(ctx, client, prog, 0, 0), stdout, jsonOut)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	res.GoLive = &run
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {})
}
