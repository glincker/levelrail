package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsURLs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps urls"
	usage := fmt.Sprintf("Usage:\n  %s %s <app> [flags]\n\nWhere an app can be reached right now: container and host port, local and LAN addresses, domains and the internal DNS name.\n%s", prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(*flag.FlagSet) {})
	if !ok {
		return code
	}
	app, ok := requireOneArg(c.fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	res, err := c.client.GetAppURLs(context.Background(), app)
	if err != nil {
		return c.fail(fmt.Errorf("get urls for %q: %w", app, err))
	}
	return c.render(res, func() {
		state := "stopped"
		if res.Running {
			state = "running"
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s, container port %d, host port %d, bind %s\n", res.App, state, res.ContainerPort, res.HostPort, res.BindAddress)
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "KIND\tADDRESS\tSTATE\tVIA")
		ownDomain := slices.ContainsFunc(res.Addresses, func(a apiclient.AppURLAddress) bool {
			return a.Via == "custom_domain" || a.Via == "apps_domain"
		})
		for _, a := range res.Addresses {
			addr := a.URL
			if addr == "" && a.Host != "" {
				addr = fmt.Sprintf("%s:%d", a.Host, a.Port)
			}
			if addr == "" {
				addr = "-"
			}
			via := a.Via
			if via == "" {
				via = "-"
			}
			if ownDomain && a.Via == "auto_dns" {
				via += " (backup)"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", a.Kind, addr, a.ReachableHint, via)
		}
		_ = tw.Flush()
		if step := appNextStepLine(prog, res.App, res.NextAction); step != "" {
			_, _ = fmt.Fprintln(stdout, step)
		}
		if hint := temporaryOffHint(context.Background(), c.client, prog, res); hint != "" {
			_, _ = fmt.Fprintln(stdout, hint)
		}
		// Best effort: a game port also has a join address, shown only when it is public.
		if gs, gerr := c.client.GetAppGameStatus(context.Background(), app); gerr == nil && gs.JoinPort > 0 {
			_, _ = fmt.Fprintln(stdout, joinLine(gs))
		}
	})
}

// temporaryOffHint names the command that brings back a switched-off temporary address
// when the app has no domain. Best effort: a failed lookup says nothing.
func temporaryOffHint(ctx context.Context, client *Client, prog string, res apiclient.AppURLs) string {
	for _, a := range res.Addresses {
		if a.Kind == "domain" {
			return ""
		}
	}
	st, err := client.GetAutoHost(ctx, res.App)
	if err != nil || st.Enabled {
		return ""
	}
	return fmt.Sprintf("temporary address is off, turn it on with: %s apps auto-host %s --on", prog, res.App)
}

// appNextStepLine words the server's next_action; an unknown value prints as is.
func appNextStepLine(prog, app, action string) string {
	switch action {
	case "":
		return ""
	case "set_apps_domain":
		return "next: set an apps base domain so apps get their own names"
	case "open_on_network":
		return "next: publish the port on your network so other devices can reach " + app
	case "publish_tunnel":
		return "next: publish the app through your tunnel to reach it from outside"
	case "add_domain":
		return "next: add a domain to " + app
	case "turn_on_names":
		return "next: turn on automatic names so " + app + " gets its LAN name"
	case "start_app":
		return fmt.Sprintf("next: start the app with %s apps start %s", prog, app)
	}
	return "next: " + action
}
