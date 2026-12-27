package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
)

// The domain check stays dashboard-only: it renders a visual DNS status, not a scriptable setup step.
func runSettingsIngress(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, settingsIngressUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, settingsIngressUsage(prog))
		return exitOK
	case "get":
		return runSettingsIngressGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runSettingsIngressSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "https":
		return runSettingsIngressHTTPS(prog, args[1:], stdout, stderr, lookupEnv)
	case "dns01":
		return runSettingsIngressDNS01(prog, args[1:], stdout, stderr, lookupEnv)
	case "cloudflare":
		return runSettingsIngressCloudflare(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown settings ingress subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, settingsIngressUsage(prog))
		return exitUsage
	}
}

func settingsIngressUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s settings ingress get [--detect-apps-domain] [flags]
  %[1]s settings ingress set [--primary-domain DOMAIN] [--acme-enabled] [--acme-email EMAIL] [--hsts-enabled] [--fallback-domains=false] [--public-https-port N] [--tls-terminated-upstream] [--apps-base-domain HOST] [--dns-cname-target HOST] [--dns-ttl SECONDS] [--dns-proxied] [flags]
  %[1]s settings ingress https [status] | enable --email EMAIL [--staging] [--wait] [flags]
  %[1]s settings ingress dns01 [show] | enable | disable [flags]
  %[1]s settings ingress cloudflare [show] | set --preset none|cloudflare [--confirm-weakening] [flags]

Configures the platform-wide primary domain and ACME (Let's Encrypt)
certificate automation. --acme-email is required whenever --acme-enabled
is set. --hsts-enabled sends Strict-Transport-Security; only enable it
once a real, browser-trusted certificate is issuing (see
docs/domains-and-ingress.md).

Run "%[1]s settings ingress <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runSettingsIngressGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if slices.Contains(args, "--detect-apps-domain") || slices.Contains(args, "-detect-apps-domain") {
		return runDetectAppsDomain(prog, args, stdout, stderr, lookupEnv)
	}
	return runListCommand(prog, args, stdout, stderr, lookupEnv, listCommandParams[ingressSettingsResource]{
		cmdLabel:  "settings ingress get",
		jsonUsage: "print the ingress settings as JSON to stdout and nothing else",
		usageText: fmt.Sprintf("Usage:\n  %s settings ingress get [flags]\n\nShows the current primary domain and ACME settings.\n--detect-apps-domain instead reports whether a wildcard record for apps.<parent> already points here.\n\nFlags:\n", prog),
		fetch: func(c *Client, ctx context.Context) (ingressSettingsResource, error) {
			return c.GetIngressSettings(ctx)
		},
		errVerb: "get ingress settings",
		print:   printIngressSettingsHuman,
	})
}

func runSettingsIngressSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "settings ingress set", "print the updated ingress settings as JSON to stdout and nothing else", stderr)
	var primaryDomain, acmeEmail, acmeDirectoryURL string
	var acmeEnabled, hstsEnabled, fallbackDomains, tlsUpstream bool
	var publicHTTPSPort, dnsTTL int
	var appsBaseDomain, dnsCNAMETarget string
	var dnsProxied bool
	fs.StringVar(&primaryDomain, "primary-domain", "", "hostname the dashboard itself is reachable at")
	fs.BoolVar(&acmeEnabled, "acme-enabled", false, "enable automatic TLS certificate issuance/renewal")
	fs.StringVar(&acmeEmail, "acme-email", "", "ACME account contact address (required when --acme-enabled is set)")
	fs.StringVar(&acmeDirectoryURL, "acme-directory-url", "", "ACME directory URL override (empty uses Caddy's own default, Let's Encrypt production)")
	fs.BoolVar(&hstsEnabled, "hsts-enabled", false, "send Strict-Transport-Security (only once a real, browser-trusted certificate is issuing)")
	fs.BoolVar(&fallbackDomains, "fallback-domains", true, "give apps without a domain an automatic <app>.<dashed-ip>.sslip.io hostname")
	fs.IntVar(&publicHTTPSPort, "public-https-port", 0, "port clients use when a proxy fronts this ingress (usually 443); 0 means the ingress listen port")
	fs.BoolVar(&tlsUpstream, "tls-terminated-upstream", false, "a proxy in front owns TLS: never run ACME here and build links with the public port")
	fs.StringVar(&appsBaseDomain, "apps-base-domain", "", "give new apps without a domain <app>.<base> and create its DNS record (empty clears)")
	fs.StringVar(&dnsCNAMETarget, "dns-cname-target", "", "create CNAME records to this host instead of A/AAAA to this server's address (empty clears)")
	fs.IntVar(&dnsTTL, "dns-ttl", 0, "TTL in seconds for records Levelrail creates; 0 is the provider's automatic TTL")
	fs.BoolVar(&dnsProxied, "dns-proxied", false, "turn Cloudflare's proxy on for created records (needs SSL mode Full strict)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s settings ingress set [flags]\n\nConfigures the primary domain and ACME settings.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	if publicHTTPSPort < 0 || publicHTTPSPort > 65535 {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("--public-https-port must be between 0 and 65535"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	// PUT /api/v1/settings/ingress replaces the whole resource, so a flag
	// left at its zero value would silently clear it. Start from what's
	// already stored and apply only the flags actually given.
	req, err := client.GetIngressSettings(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get current ingress settings: %w", err))
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "primary-domain":
			req.PrimaryDomain = primaryDomain
		case "acme-enabled":
			req.ACMEEnabled = acmeEnabled
		case "acme-email":
			req.ACMEEmail = acmeEmail
		case "acme-directory-url":
			req.ACMEDirectoryURL = acmeDirectoryURL
		case "hsts-enabled":
			req.HSTSEnabled = hstsEnabled
		case "fallback-domains":
			req.FallbackDomainsEnabled = fallbackDomains
		case "public-https-port":
			req.PublicHTTPSPort = publicHTTPSPort
		case "tls-terminated-upstream":
			req.TLSTerminatedUpstream = tlsUpstream
		case "apps-base-domain":
			req.AppsBaseDomain = appsBaseDomain
		case "dns-cname-target":
			req.DNSCNAMETarget = dnsCNAMETarget
		case "dns-ttl":
			req.DNSTTLSeconds = dnsTTL
		case "dns-proxied":
			req.DNSProxied = dnsProxied
		}
	})

	settings, err := client.UpdateIngressSettings(ctx, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set ingress settings: %w", err))
	}

	return writeScheduledTaskResult(stdout, stderr, of, settings, func() { printIngressSettingsHuman(stdout, settings) })
}

func printIngressSettingsHuman(out io.Writer, s ingressSettingsResource) {
	_, _ = fmt.Fprintf(out, "primary_domain:     %s\n", s.PrimaryDomain)
	_, _ = fmt.Fprintf(out, "acme_enabled:       %v\n", s.ACMEEnabled)
	_, _ = fmt.Fprintf(out, "acme_email:         %s\n", s.ACMEEmail)
	_, _ = fmt.Fprintf(out, "acme_directory_url: %s\n", s.ACMEDirectoryURL)
	_, _ = fmt.Fprintf(out, "hsts_enabled:       %v\n", s.HSTSEnabled)
	_, _ = fmt.Fprintf(out, "fallback_domains:   %v\n", s.FallbackDomainsEnabled)
	_, _ = fmt.Fprintf(out, "public_https_port:  %d\n", s.PublicHTTPSPort)
	_, _ = fmt.Fprintf(out, "tls_terminated_upstream: %v\n", s.TLSTerminatedUpstream)
	if s.AppsBaseDomain != "" {
		_, _ = fmt.Fprintf(out, "apps_base_domain:   %s\n", s.AppsBaseDomain)
	}
	if s.DNSCNAMETarget != "" {
		_, _ = fmt.Fprintf(out, "dns_cname_target:   %s\n", s.DNSCNAMETarget)
	}
	if s.DNSTTLSeconds != 0 || s.DNSProxied {
		_, _ = fmt.Fprintf(out, "dns_ttl_seconds:    %d (proxied: %v)\n", s.DNSTTLSeconds, s.DNSProxied)
	}
	if s.PublicHost != "" {
		_, _ = fmt.Fprintf(out, "public_host:        %s (%s)\n", s.PublicHost, s.PublicHostSource)
	} else {
		_, _ = fmt.Fprintf(out, "public_host:        (none, %s)\n", s.PublicHostSource)
	}
}

// appsDomainDetection is the output of settings ingress get --detect-apps-domain.
type appsDomainDetection struct {
	Current    string `json:"apps_base_domain,omitempty"`
	Candidate  string `json:"candidate,omitempty"`
	PublicHost string `json:"public_host,omitempty"`
	Detected   bool   `json:"detected"`
	Next       string `json:"next"`
}

// appsDomainCandidate is apps.<parent> of the dashboard's hostname, or "" without one.
func appsDomainCandidate(primary string) string {
	labels := strings.Split(strings.Trim(strings.ToLower(primary), "."), ".")
	if len(labels) < 2 || net.ParseIP(primary) != nil {
		return ""
	}
	if len(labels) > 2 {
		labels = labels[1:]
	}
	return "apps." + strings.Join(labels, ".")
}

func runDetectAppsDomain(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "settings ingress get"
	usage := fmt.Sprintf("Usage:\n  %s %s --detect-apps-domain [flags]\n\nReports whether a wildcard record for apps.<parent> already points at this server.\n%s", prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.Bool("detect-apps-domain", true, "look for a wildcard record that already points here")
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	s, err := c.client.GetIngressSettings(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("get ingress settings: %w", err))
	}
	res := appsDomainDetection{Current: s.AppsBaseDomain, Candidate: appsDomainCandidate(s.PrimaryDomain), PublicHost: s.PublicHost}
	switch {
	case res.Current != "":
		res.Next = fmt.Sprintf("already set, give existing apps names with %s domains backfill-base-domain", prog)
	case res.Candidate == "":
		res.Next = fmt.Sprintf("set one with %s settings ingress set --apps-base-domain apps.example.com", prog)
	case net.ParseIP(res.PublicHost) == nil:
		res.Next = fmt.Sprintf("this server has no public IP to compare, set it with %s settings ingress set --apps-base-domain %s", prog, res.Candidate)
	default:
		// Any label answers when the wildcard exists.
		prop, derr := c.client.CheckDNS(ctx, "wildcard-probe."+res.Candidate, "A", "")
		if derr != nil {
			return c.fail(fmt.Errorf("check dns for %q: %w", res.Candidate, derr))
		}
		for _, a := range prop.Answers {
			res.Detected = res.Detected || slices.Contains(a.Values, res.PublicHost)
		}
		if res.Detected {
			res.Next = fmt.Sprintf("use it with %s settings ingress set --apps-base-domain %s", prog, res.Candidate)
		} else {
			res.Next = fmt.Sprintf("add a DNS A record *.%s pointing at %s, then run this again", res.Candidate, res.PublicHost)
		}
	}
	return c.render(res, func() {
		if res.Current != "" {
			_, _ = fmt.Fprintf(stdout, "apps base domain: %s\n", res.Current)
		} else if res.Detected {
			_, _ = fmt.Fprintf(stdout, "wildcard *.%s already points here (%s)\n", res.Candidate, res.PublicHost)
		} else {
			_, _ = fmt.Fprintln(stdout, "no wildcard record found that points here")
		}
		_, _ = fmt.Fprintln(stdout, "next: "+res.Next)
	})
}
