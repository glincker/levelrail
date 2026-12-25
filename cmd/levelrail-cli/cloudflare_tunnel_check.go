package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// leadingArg takes the hostname when it comes before the flags.
func leadingArg(args []string) (string, []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0], args[1:]
	}
	return "", args
}

func runCloudflareTunnelCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "cloudflare-tunnel check", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s cloudflare-tunnel check HOSTNAME [flags]\n\nRequests https://HOSTNAME through Cloudflare and says what is wrong. Needs the root ability.\n\nFlags:\n", prog)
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
	res, err := client.CheckCloudflareTunnelHostname(context.Background(), hostname)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("check cloudflare tunnel hostname: %w", err))
	}
	return renderTunnelResult(stdout, stderr, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: %s\n%s\n", res.Hostname, res.Result, res.Message)
		if res.ThisServer {
			_, _ = fmt.Fprintln(stdout, "The request reached this server over https.")
		}
		if res.Service != "" {
			_, _ = fmt.Fprintf(stdout, "service URL: %s\n", res.Service)
		}
	})
}

func dashboardTunnelFlags(fs *flag.FlagSet, req *apiclient.DashboardTunnelRequest, otp *string) {
	fs.StringVar(&req.TunnelID, "tunnel", "", "tunnel id to reuse; empty reuses the running one or creates one")
	fs.BoolVar(&req.DryRun, "dry-run", false, "list the changes and apply nothing")
	fs.BoolVar(&req.Overwrite, "overwrite", false, "replace an existing DNS record or route for the hostname")
	fs.BoolVar(&req.ReplaceConnector, "replace-connector", false, "replace another tunnel this server already runs")
	fs.BoolVar(&req.AcceptPasskeyReset, "accept-passkey-reset", false, "save the URL although passkeys on the current host stop working")
	fs.StringVar(otp, "otp", "", "authenticator code, needed to apply")
}

func runCloudflareTunnelDashboard(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "cloudflare-tunnel dashboard", "print the result as JSON to stdout and nothing else", stderr)
	var req apiclient.DashboardTunnelRequest
	var otp string
	dashboardTunnelFlags(fs, &req, &otp)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s cloudflare-tunnel dashboard HOSTNAME [--dry-run] --otp CODE [flags]\n\nPuts the dashboard sign-in page on HOSTNAME through a Cloudflare tunnel. Turn on two-factor\nsign-in or Cloudflare Access first. Needs the root ability and a connected hub.\n\nFlags:\n", prog)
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
	req.Hostname = hostname
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.SetDashboardTunnel(apiclient.WithStepUpOTP(context.Background(), otp), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set dashboard tunnel: %w", stepUpHint(err)))
	}
	return renderTunnelResult(stdout, stderr, of.Format, of.Query, res, func() {
		for _, c := range res.Changes {
			_, _ = fmt.Fprintf(stdout, "  %s %s %s\n", c.Action, c.ID, c.Detail)
		}
		if res.DryRun {
			_, _ = fmt.Fprintf(stdout, "dry run, nothing changed. Needs confirmation: %s\n", orDash(strings.Join(res.NeedsConfirm, ", ")))
			if res.PasskeyWarning != "" {
				_, _ = fmt.Fprintln(stdout, res.PasskeyWarning)
			}
			return
		}
		if res.URLSet {
			_, _ = fmt.Fprintf(stdout, "done, the dashboard URL is now https://%s and plain http sign-in is refused\n", res.Hostname)
			return
		}
		_, _ = fmt.Fprintf(stdout, "set up, but the dashboard URL was not changed (check: %s). Run this command again to retry.\n", orDash(res.CheckResult))
	})
}

func renderTunnelResult(stdout, stderr io.Writer, format outputFormat, query string, data any, table func()) int {
	if err := renderResult(stdout, format, query, data, table); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runCloudflareTunnelRoutes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "cloudflare-tunnel routes", "print the routes as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s cloudflare-tunnel routes [flags]\n\nLists the routes the running connector logged and which cannot reach their service.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	routes, err := client.GetCloudflareTunnelRoutes(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get cloudflare tunnel routes: %w", err))
	}
	return renderTunnelResult(stdout, stderr, of.Format, of.Query, routes, func() {
		for _, r := range routes {
			_, _ = fmt.Fprintf(stdout, "%s%s -> %s\n", r.Hostname, r.Path, r.Service)
			if r.Error != "" {
				_, _ = fmt.Fprintf(stdout, "  unreachable (%s), use: %s\n", r.Error, orDash(r.Suggested))
			}
			for _, w := range r.Warnings {
				_, _ = fmt.Fprintf(stdout, "  warning: %s\n", tunnelRouteWarning(w))
			}
		}
	})
}

func tunnelRouteWarning(code string) string {
	switch code {
	case "wildcard_depth":
		return "Cloudflare's free certificate does not cover a wildcard below a subdomain"
	case "https_ip":
		return "an https service by IP needs Origin Server Name or No TLS Verify"
	}
	return code
}
