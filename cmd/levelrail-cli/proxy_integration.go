package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runProxyIntegration handles "proxy setup|status|apply|verify|disable".
func runProxyIntegration(prog, sub string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "proxy "+sub, "print the result as JSON to stdout and nothing else", stderr)
	var confirm, retryCert bool
	var dir, domain, provider, certDir string
	switch sub {
	case "setup":
		fs.BoolVar(&confirm, "confirm", false, "apply the changes; without it setup is a dry run")
		fs.StringVar(&dir, "dynamic-dir", "", "host directory the proxy reads route files from, when it cannot be detected")
		fs.StringVar(&provider, "provider", "", "traefik, nginx, caddy, haproxy or auto (default: the proxy detected on this server)")
		fs.StringVar(&certDir, "cert-dir", "", "nginx: certificate directory inside the proxy container, when it cannot be detected")
	case "verify":
		fs.StringVar(&domain, "domain", "", "verify only this domain")
		fs.BoolVar(&retryCert, "retry-cert", false, "with --domain: make the proxy re-attempt a failed certificate request first (Traefik file routes)")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, proxyUsage(prog)); fs.PrintDefaults() }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.ProxyIntegration
	var err error
	switch sub {
	case "setup":
		res, err = client.SetupProxyIntegration(ctx, apiclient.ProxySetupRequest{Confirm: confirm, DynamicDir: dir, Provider: provider, CertDir: certDir})
	case "status", "routes":
		res, err = client.GetProxyIntegration(ctx)
	case "apply":
		res, err = client.ApplyProxyIntegration(ctx)
	case "verify":
		res, err = client.VerifyProxyIntegrationOpts(ctx, domain, retryCert)
	case "disable":
		res, err = disableProxyIntegration(ctx, client)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("proxy %s: %w", sub, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		if sub == "routes" {
			printProxyRoutes(stdout, res)
			return
		}
		printProxyIntegration(stdout, prog, sub, res)
	})
}

// runProxyCheck handles "proxy check"; a check that fails exits non-zero.
func runProxyCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "proxy check", "print the result as JSON to stdout and nothing else", stderr)
	var req apiclient.ProxyCheckRequest
	fs.StringVar(&req.Provider, "provider", "", "traefik, nginx, caddy or haproxy")
	fs.StringVar(&req.Address, "address", "", "your proxy's host or host:port (default port 443)")
	fs.StringVar(&req.Domain, "domain", "", "app domain to ask for (default: the first routed one)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, proxyUsage(prog)); fs.PrintDefaults() }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	res, err := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv).CheckProxyIntegration(context.Background(), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("proxy check: %w", err))
	}
	code := writeResult(stdout, stderr, of, res, func() {
		state := "in use"
		if !res.OK {
			state = "not working (" + res.Code + ")"
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", state, res.Message)
		if res.Warning != "" {
			_, _ = fmt.Fprintf(stdout, "warning: %s\n", res.Warning)
		}
		if res.Code == "redirect_loop" {
			_, _ = fmt.Fprintf(stdout, "fix: %s settings ingress set --tls-terminated-upstream\n(tls_terminated_upstream: false -> true; this server then stops requesting certificates)\n", prog)
		}
	})
	if code == exitOK && !res.OK {
		return exitCheckFailed
	}
	return code
}

// printProxyRoutes prints one line per managed route, using only fields the
// server already reports, so nothing here is guessed from the proxy.
func printProxyRoutes(out io.Writer, r apiclient.ProxyIntegration) {
	_, _ = fmt.Fprintf(out, "provider: %s, integration: %s\n", orDash(r.Provider), r.Settings.Integration)
	if len(r.Domains) == 0 {
		_, _ = fmt.Fprintln(out, "no managed routes")
		return
	}
	for _, d := range r.Domains {
		tls := "unchecked"
		if c := d.Certificate; c != nil {
			tls = fmt.Sprintf("%s until %s valid=%v", orDash(c.Issuer), c.NotAfter, c.Valid)
		}
		_, _ = fmt.Fprintf(out, "%s -> %s (%s) file=%s state=%s tls=%s\n", d.Domain, d.Target, orDash(d.App), orDash(d.File), d.State, tls)
	}
}

// disableProxyIntegration keeps the saved values so the next pass can find
// and remove its own files.
func disableProxyIntegration(ctx context.Context, client *apiclient.Client) (apiclient.ProxyIntegration, error) {
	cur, err := client.GetProxyIntegration(ctx)
	if err != nil {
		return apiclient.ProxyIntegration{}, err
	}
	s := cur.Settings
	s.Integration = "off"
	if _, err := client.UpdateProxyIntegrationSettings(ctx, s); err != nil {
		return apiclient.ProxyIntegration{}, err
	}
	return client.GetProxyIntegration(ctx)
}

func printProxyIntegration(out io.Writer, prog, sub string, r apiclient.ProxyIntegration) {
	d := r.Detected
	if d.Kind == "none" || d.Kind == "" {
		_, _ = fmt.Fprintln(out, "proxy: none detected")
	} else {
		_, _ = fmt.Fprintf(out, "proxy: %s in container %s (%s), ports %v\n", d.Kind, d.Container, d.Image, d.PublishedPorts)
		_, _ = fmt.Fprintf(out, "  dir %s, entrypoints %s/%s, resolver %s, upstream %s\n", orDash(d.DynamicDir), orDash(d.EntrypointHTTP), orDash(d.EntrypointHTTPS), orDash(d.CertResolver), orDash(d.UpstreamHost))
	}
	for _, m := range d.Missing {
		_, _ = fmt.Fprintf(out, "  missing: %s\n", m)
	}
	_, _ = fmt.Fprintf(out, "integration: %s (provider %s)\n", r.Settings.Integration, orDash(r.Provider))
	if sub == "setup" && r.Manual {
		_, _ = fmt.Fprintln(out, "mode: manual, nothing is applied for this proxy. Add this to its configuration:")
		_, _ = fmt.Fprintf(out, "\n%s\n", r.Snippet)
		return
	}
	if sub == "setup" {
		verb := "changed"
		if r.DryRun {
			verb = "would change"
		}
		if len(r.Changes) == 0 {
			_, _ = fmt.Fprintln(out, "setup: nothing to change")
		}
		for _, c := range r.Changes {
			_, _ = fmt.Fprintf(out, "setup %s %s\n", verb, c)
		}
	}
	for _, dom := range r.Domains {
		line := fmt.Sprintf("%s -> %s %s [%s]", dom.Domain, dom.Target, dom.App, dom.State)
		if dom.CheckedAt != "" {
			line += fmt.Sprintf(" reachable=%v", dom.Reachable)
			if dom.Certificate != nil {
				line += fmt.Sprintf(" cert=%s until %s valid=%v trusted=%v expired=%v", dom.Certificate.Issuer, dom.Certificate.NotAfter, dom.Certificate.Valid, dom.Certificate.Trusted, dom.Certificate.Expired)
			}
		}
		if dom.LastError != "" {
			line += ": " + dom.LastError
		}
		_, _ = fmt.Fprintln(out, strings.TrimSpace(line))
		printProxyDiagnosis(out, dom)
	}
	for _, s := range r.Steps {
		_, _ = fmt.Fprintf(out, "[%s] %s: %s\n", s.State, s.ID, s.Detail)
	}
	if sub == "setup" && r.DryRun {
		_, _ = fmt.Fprintf(out, "\nRun %s proxy setup --confirm to apply.\n", prog)
	}
}

func printProxyDiagnosis(out io.Writer, dom apiclient.ProxyDomain) {
	if dom.Diagnosis == "" {
		return
	}
	_, _ = fmt.Fprintf(out, "  diagnosis: %s\n", dom.Diagnosis)
	if dom.Hint != "" {
		_, _ = fmt.Fprintf(out, "  fix: %s\n", dom.Hint)
	}
	for _, e := range dom.Evidence {
		_, _ = fmt.Fprintf(out, "  evidence: %s\n", e)
	}
	if dom.Snippet != "" {
		_, _ = fmt.Fprintf(out, "  snippet:\n    %s\n", strings.ReplaceAll(dom.Snippet, "\n", "\n    "))
	}
}
