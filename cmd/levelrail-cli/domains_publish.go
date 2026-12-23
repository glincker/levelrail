package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func printPublish(w io.Writer, res apiclient.PublishApp) {
	if res.Advice.Recommended != "" {
		_, _ = fmt.Fprintf(w, "recommended: %s (%s)\n", res.Advice.Recommended, publishReason(res.Advice.Reason))
	}
	if res.Manual {
		_, _ = fmt.Fprintf(w, "no connected Cloudflare account or hostname. Tunnel service URL: %s\n", res.Service)
		return
	}
	_, _ = fmt.Fprintf(w, "path: visitor -> Cloudflare -> tunnel %s -> %s -> %s\n", orDash(res.TunnelName), res.Service, res.AppID)
	for _, c := range res.Changes {
		_, _ = fmt.Fprintf(w, "  %s %s %s\n", c.Action, c.ID, c.Detail)
		if c.ID == "certificate" && c.Action == "internal" {
			_, _ = fmt.Fprintln(w, "  this server uses its own certificate for the hostname, so the route sets No TLS Verify")
		}
	}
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

func runDomainsPublish(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains publish", "print the result as JSON to stdout and nothing else", stderr)
	var req apiclient.PublishAppRequest
	fs.StringVar(&req.AppID, "app", "", "app to publish")
	fs.StringVar(&req.TunnelID, "tunnel", "", "tunnel id; default is the running one, or a new one")
	fs.BoolVar(&req.DryRun, "dry-run", false, "show the path and the changes without making them")
	fs.BoolVar(&req.Overwrite, "overwrite", false, "replace an existing DNS record or route")
	fs.BoolVar(&req.ReplaceConnector, "replace-connector", false, "switch this server's connector from another tunnel")
	otp := fs.String("otp", "", "one-time code for the step-up check")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains publish HOSTNAME --app APP [--dry-run] --otp CODE [flags]\n\nPuts an app on a public hostname through a Cloudflare tunnel.\n\nFlags:\n", prog)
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
	if hostname == "" || req.AppID == "" {
		fs.Usage()
		return exitUsage
	}
	req.Hostname = hostname
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.PublishApp(apiclient.WithStepUpOTP(context.Background(), *otp), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("publish app: %w", stepUpHint(err)))
	}
	return renderTunnelResult(stdout, stderr, of.Format, of.Query, res, func() {
		printPublish(stdout, res)
		switch {
		case res.DryRun:
			if len(res.NeedsConfirm) == 0 {
				_, _ = fmt.Fprintln(stdout, "dry run, nothing changed")
				return
			}
			_, _ = fmt.Fprintf(stdout, "dry run, nothing changed. Needs confirmation: %s\n", strings.Join(res.NeedsConfirm, ", "))
		case res.CheckResult == "ok":
			_, _ = fmt.Fprintf(stdout, "published: https://%s\n", res.Hostname)
		default:
			_, _ = fmt.Fprintf(stdout, "set up, not answering yet (%s). Check again with: %s cloudflare-tunnel check %s\n", orDash(res.CheckResult), prog, res.Hostname)
		}
	})
}

func runDomainsPublished(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains published", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains published APP [flags]\n\nLists the hostnames publishing set up for an app.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	app, args := leadingArg(args)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if app == "" {
		app = fs.Arg(0)
	}
	if app == "" {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ListPublished(context.Background(), app)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list published hostnames: %w", err))
	}
	return renderTunnelResult(stdout, stderr, of.Format, of.Query, res, func() {
		for _, h := range res {
			_, _ = fmt.Fprintf(stdout, "%s -> %s\n", h.Hostname, h.Service)
		}
	})
}

func runDomainsUnpublish(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains unpublish", "print the result as JSON to stdout and nothing else", stderr)
	app := fs.String("app", "", "app the hostname was published for")
	dry := fs.Bool("dry-run", false, "show what would be removed")
	otp := fs.String("otp", "", "one-time code for the step-up check")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains unpublish HOSTNAME --app APP [--dry-run] --otp CODE [flags]\n\nRemoves only what publishing that hostname created.\n\nFlags:\n", prog)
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
	if hostname == "" || *app == "" {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.UnpublishApp(apiclient.WithStepUpOTP(context.Background(), *otp), *app, hostname, *dry)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("unpublish app: %w", stepUpHint(err)))
	}
	return renderTunnelResult(stdout, stderr, of.Format, of.Query, res, func() {
		for _, c := range res.Changes {
			_, _ = fmt.Fprintf(stdout, "  %s %s %s\n", c.Action, c.ID, c.Detail)
		}
	})
}
