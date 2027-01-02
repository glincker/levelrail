package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

var httpsWaitPoll = 3 * time.Second

// runSettingsIngressHTTPS implements "settings ingress https [status|enable]":
// the CLI counterpart of the dashboard's one-click Enable HTTPS card.
func runSettingsIngressHTTPS(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	verb := "status"
	if len(args) > 0 && (args[0] == "status" || args[0] == "enable") {
		verb, args = args[0], args[1:]
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "settings ingress https "+verb, "print the HTTPS status as JSON to stdout and nothing else", stderr)
	var email string
	var staging bool
	var wait time.Duration
	if verb == "enable" {
		fs.StringVar(&email, "email", "", "ACME account contact address (default: your admin account email)")
		fs.BoolVar(&staging, "staging", false, "use Let's Encrypt staging: untrusted certificate, but no real rate limits")
		fs.DurationVar(&wait, "wait", 0, "wait up to this long for the certificate (for example 2m)")
	}
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s settings ingress https status [flags]\n  %s settings ingress https enable [--email EMAIL] [--staging] [--wait 2m] [flags]\n\nEnable points the dashboard at <dashed-ip>.sslip.io and issues a real\nLet's Encrypt certificate for it, with no DNS setup. The contact email\ndefaults to your admin account email. Once the https address is saved as the\ndashboard URL, plain HTTP sign-in stops working.\n\nFlags:\n", prog, prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var status httpsStatusResource
	var err error
	if verb == "enable" {
		status, err = client.EnableHTTPS(ctx, enableHTTPSRequest{Email: email, Staging: staging})
		if err == nil && wait > 0 {
			status, err = waitForHTTPS(ctx, client, status, wait)
		}
	} else {
		status, err = client.GetHTTPSStatus(ctx)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("https %s: %w", verb, err))
	}
	return writeResult(stdout, stderr, of, status, func() { printHTTPSStatusHuman(stdout, status) })
}

func waitForHTTPS(ctx context.Context, client *Client, status httpsStatusResource, wait time.Duration) (httpsStatusResource, error) {
	deadline := time.Now().Add(wait)
	guard := newPollGuard()
	for status.State == "pending" && time.Now().Before(deadline) {
		time.Sleep(httpsWaitPoll)
		next, err := client.GetHTTPSStatus(ctx)
		if err != nil {
			if err = guard.failed(err); err != nil {
				return status, err
			}
			continue
		}
		guard.ok()
		status = next
	}
	return status, nil
}

func printHTTPSStatusHuman(out io.Writer, s httpsStatusResource) {
	_, _ = fmt.Fprintf(out, "state:      %s\n", s.State)
	if s.Domain != "" {
		_, _ = fmt.Fprintf(out, "domain:     %s\n", s.Domain)
	}
	if s.State == "off" && s.SuggestedDomain != "" {
		_, _ = fmt.Fprintf(out, "suggested:  %s (run: settings ingress https enable%s)\n", s.SuggestedDomain, enableEmailHint(s.DefaultEmail))
	}
	if s.State == "issued" {
		_, _ = fmt.Fprintf(out, "issuer:     %s\n", s.Issuer)
		if s.NotAfter != nil {
			_, _ = fmt.Fprintf(out, "expires:    %s\n", s.NotAfter.Format(time.RFC3339))
		}
		if s.Staging {
			_, _ = fmt.Fprintln(out, "note:       staging certificate, browsers will not trust it")
		} else {
			_, _ = fmt.Fprintf(out, "dashboard:  https://%s\n", s.Domain)
			_, _ = fmt.Fprintln(out, "note:       plain HTTP sign-in stops once the https dashboard URL is saved")
			_, _ = fmt.Fprintf(out, "next:       settings dashboard-url set --url https://%s (clears the dashboard_url_https doctor warning)\n", s.Domain)
		}
	}
	for _, p := range s.Preflight {
		if !p.Reachable {
			_, _ = fmt.Fprintf(out, "warning:    port %d did not answer on the public address; open it in your firewall (can be a false alarm behind some routers)\n", p.Port)
		}
	}
	if s.Notice != "" {
		_, _ = fmt.Fprintf(out, "notice:     %s\n", s.Notice)
	}
	if s.Error != "" {
		_, _ = fmt.Fprintf(out, "error:      %s\n", s.Error)
		_, _ = fmt.Fprintf(out, "hint:       %s\n", httpsHintText(s.Hint))
		_, _ = fmt.Fprintln(out, "re-check:   settings ingress https status (or run enable again once fixed)")
	}
}

func enableEmailHint(def string) string {
	if def == "" {
		return " --email you@yourdomain.com"
	}
	return fmt.Sprintf(", contact defaults to %s", def)
}

func httpsHintText(hint string) string {
	switch hint {
	case "rate_limited":
		return "Let's Encrypt rate limit hit. Wait, or try --staging while debugging."
	case "unreachable":
		return "the CA could not reach port 80 on this server. Open ports 80 and 443 in the firewall and cloud security group."
	case "dns":
		return "the hostname did not resolve to this server. Check that the public IP is correct."
	case "caa":
		return "a CAA record forbids this CA from issuing for the hostname."
	}
	return "see the control plane log for the full CA response."
}
