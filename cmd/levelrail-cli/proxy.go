package main

import (
	"context"
	"fmt"
	"io"
)

// runProxy handles "proxy [--domain D | --app NAME] [--proxy KIND] [--verify]"
// and the managed route subcommands.
func runProxy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "repo":
			return runProxyRepo(prog, args[1:], stdout, stderr, lookupEnv)
		case "import":
			return runProxyImport(prog, args[1:], stdout, stderr, lookupEnv)
		case "import-nginx":
			return runProxyImport(prog, append([]string{"nginx"}, args[1:]...), stdout, stderr, lookupEnv)
		case "config":
			return runProxyConfig(prog, args[1:], stdout, stderr, lookupEnv)
		case "export":
			return runProxyExport(prog, args[1:], stdout, stderr, lookupEnv)
		case "install":
			return runProxyInstall(prog, args[1:], stdout, stderr, lookupEnv)
		case "setup", "status", "apply", "verify", "disable", "routes":
			return runProxyIntegration(prog, args[0], args[1:], stdout, stderr, lookupEnv)
		case "check":
			return runProxyCheck(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "proxy", "print the guide as JSON to stdout and nothing else", stderr)
	var domain, kind, app string
	var verify bool
	fs.StringVar(&domain, "domain", "", "hostname to serve the dashboard on, for example console.example.com")
	fs.StringVar(&app, "app", "", "build the snippet for this app's domain (upstream: the ingress HTTP port) instead of the dashboard")
	fs.StringVar(&kind, "proxy", "", "traefik, nginx or caddy (default: the one detected on this server)")
	fs.BoolVar(&verify, "verify", false, "check that the domain already reaches this dashboard")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, proxyUsage(prog)); fs.PrintDefaults() }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	g, err := client.GetReverseProxyGuide(context.Background(), domain, kind, app, verify)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("reverse proxy guide: %w", err))
	}
	return writeResult(stdout, stderr, of, g, func() {
		if len(g.Holders) == 0 {
			_, _ = fmt.Fprintln(stdout, "Nothing else publishes port 80 or 443 on this server.")
		}
		for _, h := range g.Holders {
			_, _ = fmt.Fprintf(stdout, "port %d is published by %s (%s)\n", h.Port, h.Container, h.Image)
		}
		if g.Plan == nil {
			if domain == "" && app == "" {
				_, _ = fmt.Fprintf(stdout, "\nRun again with --domain console.example.com or --app NAME for the configuration, or %s proxy setup to let this server manage the routes.\n", prog)
			}
			return
		}
		_, _ = fmt.Fprintf(stdout, "\nPut %s behind %s:\n", g.Plan.Domain, g.Plan.Proxy)
		for i, s := range g.Plan.Steps {
			_, _ = fmt.Fprintf(stdout, "%d. %s\n", i+1, s)
		}
		_, _ = fmt.Fprintf(stdout, "\n%s\n", g.Plan.Snippet)
		if g.Check != nil {
			state := "not reachable yet"
			if g.Check.Reachable {
				state = "reachable: the domain serves this dashboard"
			}
			_, _ = fmt.Fprintf(stdout, "Check: %s. %s\n", state, g.Check.Detail)
		}
	})
}

func proxyUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s proxy [--domain D | --app NAME] [--proxy traefik|nginx|caddy] [--verify]
  %[1]s proxy setup [--confirm] [--provider traefik|nginx|caddy|haproxy|auto] [--dynamic-dir DIR] [--cert-dir DIR]
  %[1]s proxy install [--provider traefik] [--confirm]
  %[1]s proxy status
  %[1]s proxy routes
  %[1]s proxy config [--app NAME] [--node ID]   read-only Caddy routes and published ports
  %[1]s proxy apply
  %[1]s proxy verify [--domain D [--retry-cert]]
  %[1]s proxy disable
  %[1]s proxy check --provider traefik|nginx|caddy|haproxy --address HOST[:PORT] [--domain D]
  %[1]s proxy import nginx <file or dir> [--out dir] [--app NAME=APP] [--strict] [--container C --cert-dir DIR --dynamic-dir DIR]
  %[1]s proxy import-nginx <file or dir> (same as proxy import nginx)
  %[1]s proxy import caddy <Caddyfile or dir> [--out dir] [--app NAME=APP] [--strict]
  %[1]s proxy repo list|connect|show|check|releases|disconnect   proxy configuration kept in Git
  %[1]s proxy export (print the managed proxy as a ProxyIntegration document for apply)

routes lists the domain to upstream routes this server manages for the detected proxy
(nginx, Traefik) with the file, state and certificate of each. apply rewrites them and, for
nginx, runs nginx -t and reloads only when it passes.

Without a subcommand: shows what holds ports 80 and 443 and the configuration to paste
into that proxy, for the dashboard (--domain) or an app's domain (--app).

setup detects the proxy that owns ports 80 and 443. For Traefik and nginx, --confirm lets
this server write one route file per domain into the proxy's directory (nginx is checked
with nginx -t and reloaded, and rolled back if it refuses). For caddy and haproxy it only
prints the configuration to add by hand. Without --confirm it only prints what would change.
check sends one request for an app domain through your own proxy at --address. Only when it
reaches this server is that proxy saved as in use; otherwise it says why. disable clears it.

--provider picks the proxy; auto (the default) uses the one detected.

install starts a pinned Traefik container for you when none runs on this server, through the
Docker API: it publishes ports 80 and 443, writes a minimal static configuration and a route
directory under the data directory, and refuses if either port is already in use. Without
--confirm it only prints the plan.

Flags:
`, prog)
}
