package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/standalone"
)

func printPublish(w io.Writer, res apiclient.PublishApp) {
	if res.Advice.Recommended != "" {
		_, _ = fmt.Fprintf(w, "recommended: %s (%s)\n", res.Advice.Recommended, publishReason(res.Advice.Reason))
	}
	if res.Manual {
		_, _ = fmt.Fprintf(w, "no connected Cloudflare account or hostname. Tunnel service URL: %s\n", res.Service)
		return
	}
	_, _ = fmt.Fprintf(w, "path: visitor -> Cloudflare -> tunnel %s -> %s -> %s\n", orDash(res.TunnelName), res.Service, publishOwnerLabel(res.AppID))
	if res.Target != "" {
		_, _ = fmt.Fprintf(w, "target: %s\n", res.Target)
	}
	for _, c := range res.Changes {
		_, _ = fmt.Fprintf(w, "  %s %s %s\n", c.Action, c.ID, c.Detail)
		if c.ID == "certificate" && c.Action == "internal" {
			_, _ = fmt.Fprintln(w, "  this server uses its own certificate for the hostname, so the route sets No TLS Verify")
		}
	}
}

// publishOwner names the owner on the wire: no name means a proxied domain.
func publishOwner(name string) string {
	if name = strings.TrimSpace(name); name == "" {
		return standalone.Scope
	}
	return name
}

func publishOwnerLabel(id string) string {
	if id == standalone.Scope {
		return "proxied domain"
	}
	return id
}

func publishReason(code string) string {
	switch code {
	case "nas":
		return "a NAS usually sits behind a router with 80 and 443 in use"
	case "private_address":
		return "this server has no public address"
	case "nonstandard_ports":
		return "this server does not serve HTTPS on 443"
	case "tunnel_connected":
		return "a tunnel is already connected"
	case "public_address":
		return "this server has a public address, so pointing DNS at it also works"
	}
	return code
}

// publishResult adds the one next step to the publish answer.
type publishResult struct {
	apiclient.PublishApp
	Next string `json:"next,omitempty"`
}

func unpublishCommand(prog string, res apiclient.PublishApp) string {
	owner := ""
	if res.AppID != "" && res.AppID != standalone.Scope {
		owner = " --app " + res.AppID
	}
	return fmt.Sprintf("%s domains unpublish %s%s --otp CODE", prog, res.Hostname, owner)
}

func publishNext(prog string, res apiclient.PublishApp) string {
	switch {
	case res.DryRun || res.Manual:
		return ""
	case res.CheckResult == "ok":
		return "remove it with " + unpublishCommand(prog, res)
	}
	return fmt.Sprintf("check again with %s cloudflare-tunnel check %s", prog, res.Hostname)
}

func runDomainsPublish(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains publish", "print the result as JSON to stdout and nothing else", stderr)
	var req apiclient.PublishAppRequest
	fs.StringVar(&req.AppID, "app", "", "app or static site to publish; omit it for a proxied domain")
	fs.StringVar(&req.TunnelID, "tunnel", "", "tunnel id; default is the running one, or a new one")
	fs.BoolVar(&req.DryRun, "dry-run", false, "show the path and the changes without making them")
	fs.BoolVar(&req.Overwrite, "overwrite", false, "replace an existing DNS record or route")
	fs.BoolVar(&req.ReplaceConnector, "replace-connector", false, "switch this server's connector from another tunnel")
	otp := fs.String("otp", "", "one-time code for the step-up check")
	wait := fs.Bool("wait", false, "poll until the hostname answers, non-zero exit on timeout")
	timeout := fs.Duration("timeout", 0, "how long --wait polls (default: runtime setting domains.wait_timeout)")
	poll := fs.Duration("poll", 0, "how often --wait polls (default: runtime setting domains.wait_poll)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains publish HOSTNAME [--app NAME] [--dry-run] --otp CODE [flags]\n\nPuts an app, a static site or a proxied domain on a public hostname through\na Cloudflare tunnel.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	hostname, args := leadingArg(args)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if hostname == "" {
		hostname = fs.Arg(0)
	}
	if hostname == "" {
		fs.Usage()
		return exitUsage
	}
	if *wait && req.DryRun {
		_, _ = fmt.Fprintf(stderr, "%s domains publish: --wait cannot be combined with --dry-run\n", prog)
		return exitUsage
	}
	req.Hostname, req.AppID = hostname, publishOwner(req.AppID)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if !req.DryRun {
		// The hash makes the server refuse when what it would do changed after this plan.
		plan := req
		plan.DryRun = true
		planned, err := client.PublishApp(context.Background(), plan)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("plan publishing %q: %w", hostname, err))
		}
		req.PlanHash = planned.PlanHash
	}
	res, err := client.PublishApp(apiclient.WithStepUpOTP(context.Background(), *otp), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("publish %q: %w", hostname, stepUpHint(err)))
	}
	if *wait && res.Manual {
		return reportError(stdout, stderr, jsonOut, newValidationError("cannot wait for %q: no connected Cloudflare account, nothing was published", hostname))
	}
	if *wait && res.CheckResult != "ok" {
		ctx := context.Background()
		pollWait(ctx, resolveWaitOptions(ctx, client, prog, *timeout, *poll), func(ctx context.Context) bool {
			check, cerr := client.CheckCloudflareTunnelHostname(ctx, res.Hostname)
			if cerr != nil {
				return false
			}
			res.CheckResult = check.Result
			return check.Result == "ok"
		})
	}
	out := publishResult{PublishApp: res, Next: publishNext(prog, res)}
	code := renderTunnelResult(stdout, stderr, of.Format, of.Query, out, func() {
		printPublish(stdout, res)
		switch {
		case res.DryRun:
			if len(res.NeedsConfirm) == 0 {
				_, _ = fmt.Fprintln(stdout, "dry run, nothing changed")
				return
			}
			_, _ = fmt.Fprintf(stdout, "dry run, nothing changed. Needs confirmation: %s\n", strings.Join(res.NeedsConfirm, ", "))
			return
		case res.CheckResult == "ok":
			_, _ = fmt.Fprintf(stdout, "published: https://%s\n", res.Hostname)
		default:
			_, _ = fmt.Fprintf(stdout, "set up, not answering yet (%s)\n", orDash(res.CheckResult))
		}
		if out.Next != "" {
			_, _ = fmt.Fprintln(stdout, "next: "+out.Next)
		}
	})
	if code == exitOK && *wait && res.CheckResult != "ok" {
		return exitNotLive
	}
	return code
}

func runDomainsPublished(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains published", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains published [APP | --orphaned] [flags]\n\nLists the hostnames publishing set up for an app or static site, or for\nproxied domains without a name. --orphaned lists those nothing serves any more.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	orphaned := fs.Bool("orphaned", false, "list addresses whose app or domain is gone")
	app, args := leadingArg(args)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if app == "" {
		app = fs.Arg(0)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var res []apiclient.PublishedHost
	var err error
	if *orphaned {
		res, err = client.ListLeftoverPublished(context.Background())
	} else {
		res, err = client.ListPublished(context.Background(), publishOwner(app))
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list published hostnames: %w", err))
	}
	return renderTunnelResult(stdout, stderr, of.Format, of.Query, res, func() {
		for _, h := range res {
			_, _ = fmt.Fprintf(stdout, "%s -> %s\n", h.Hostname, h.Service)
			if !*orphaned {
				continue
			}
			owner := ""
			if h.AppID != standalone.Scope {
				owner = " --app " + h.AppID
			}
			_, _ = fmt.Fprintf(stdout, "  remove with: %s domains unpublish %s%s --otp CODE\n", prog, h.Hostname, owner)
		}
	})
}

func runDomainsUnpublish(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains unpublish", "print the result as JSON to stdout and nothing else", stderr)
	app := fs.String("app", "", "app or static site the hostname was published for; omit it for a proxied domain")
	dry := fs.Bool("dry-run", false, "show what would be removed")
	otp := fs.String("otp", "", "one-time code for the step-up check")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains unpublish HOSTNAME [--app NAME] [--dry-run] --otp CODE [flags]\n\nRemoves only what publishing that hostname created.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	hostname, args := leadingArg(args)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if hostname == "" {
		hostname = fs.Arg(0)
	}
	if hostname == "" {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.UnpublishApp(apiclient.WithStepUpOTP(context.Background(), *otp), publishOwner(*app), hostname, *dry)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("unpublish %q: %w", hostname, stepUpHint(err)))
	}
	return renderTunnelResult(stdout, stderr, of.Format, of.Query, res, func() {
		for _, c := range res.Changes {
			_, _ = fmt.Fprintf(stdout, "  %s %s %s\n", c.Action, c.ID, c.Detail)
		}
	})
}
