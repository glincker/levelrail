package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runProxyOptions handles "proxy options [--use KIND] [--domain D | --app NAME]".
func runProxyOptions(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: f74ba3d0741f
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "proxy options", "print the options as JSON to stdout and nothing else", stderr)
	use := fs.String("use", "", "show how to switch to builtin, nginx, traefik or caddy")
	domain := fs.String("domain", "", "with --use: render the configuration for this dashboard domain")
	app := fs.String("app", "", "with --use: render the configuration for this app's domain")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, proxyUsage(prog)); fs.PrintDefaults() }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	res, err := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv).GetProxyOptions(context.Background(), *use, *domain, *app)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("proxy options: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printProxyOptions(stdout, prog, res) })
}

func printProxyOptions(w io.Writer, prog string, r apiclient.ProxyOptions) {
	for _, h := range r.Holders {
		_, _ = fmt.Fprintf(w, "port %d is published by %s (%s)\n", h.Port, h.Container, h.Image)
	}
	if r.Switch == nil {
		for _, o := range r.Options {
			tags := ""
			if o.Recommended {
				tags += " (recommended)"
			}
			if o.Selected {
				tags += " [in use]"
			}
			if o.Detected {
				tags += " [detected]"
			}
			restart := "no"
			if o.RestartRequired {
				restart = "yes"
			}
			_, _ = fmt.Fprintf(w, "\n%s: %s%s\n  https:    %s\n  deploys:  %s\n  restart to switch: %s\n", o.Kind, o.Title, tags, o.HTTPS, o.Deploys, restart)
		}
		_, _ = fmt.Fprintf(w, "\nTo see how to switch: %s proxy options --use KIND [--domain D | --app NAME]\n", prog)
		return
	}
	s := r.Switch
	_, _ = fmt.Fprintf(w, "\nSwitching to %s. Nothing has been changed.\n", s.Use)
	if s.RestartRequired {
		_, _ = fmt.Fprintln(w, "This needs a restart of the control plane.")
	}
	for i, c := range s.Commands {
		_, _ = fmt.Fprintf(w, "\n%d. %s\n   %s\n", i+1, c.Why, c.Run)
	}
	if s.Plan != nil {
		_, _ = fmt.Fprintf(w, "\nConfiguration for %s (upstream %s):\n\n%s\n", s.Plan.Domain, s.Plan.UpstreamURL, s.Plan.Snippet)
		if s.Plan.Rebind != "" {
			_, _ = fmt.Fprintf(w, "The proxy runs in a container, so the listener must move: %s (restart required)\n", s.Plan.Rebind)
		}
	}
	for _, n := range s.Notes {
		_, _ = fmt.Fprintf(w, "note: %s\n", n)
	}
}
