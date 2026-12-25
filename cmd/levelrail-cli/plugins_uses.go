package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runPluginsUses(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b569ee43cbd6
	fs, tokenP, apiP, profP, jsonP, outP, qP := apiFlagSet(prog, "plugins uses", "print the uses as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pluginsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profP, jsonP, outP, qP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "plugins uses", "plugin name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	uses, err := client.GetPluginUses(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plugin uses %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, uses, func() { printPluginUses(stdout, prog, name, uses) })
}

// runPluginsStop disables or removes a plugin, printing what uses it first. Only --if-unused makes it stop.
func runPluginsStop(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiP, profP, jsonP, outP, qP := apiFlagSet(prog, "plugins "+verb, "print the result as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pluginsUsage(prog)) }
	ifUnused := fs.Bool("if-unused", false, "do nothing if anything uses the plugin or a use cannot be checked")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profP, jsonP, outP, qP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "plugins "+verb, "plugin name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plugins %s %q: %w", verb, name, err))
	}

	uses, err := client.GetPluginUses(ctx, name)
	switch {
	case err != nil && *ifUnused:
		return fail(fmt.Errorf("could not check what uses it, nothing was changed: %w", err))
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "warning: could not check what uses %q: %v\n", name, err)
	default:
		printPluginUses(stderr, prog, name, uses)
		if *ifUnused && (uses.InUse || len(uses.NotChecked) > 0) {
			return fail(fmt.Errorf("it is in use or not fully checked, nothing was changed"))
		}
	}

	if verb == "disable" {
		disable := client.DisablePlugin
		if *ifUnused {
			disable = client.DisablePluginIfUnused
		}
		p, err := disable(ctx, name)
		if err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, p, func() { printPlugin(stdout, p) })
	}
	remove := client.RemovePlugin
	if *ifUnused {
		remove = client.RemovePluginIfUnused
	}
	if err := remove(ctx, name); err != nil {
		return fail(err)
	}
	return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"name": name, "status": "removed"}, func() {
		_, _ = fmt.Fprintf(stdout, "plugin %q removed\n", name)
	})
}

func printPluginUses(out io.Writer, prog, name string, u apiclient.PluginUses) {
	line := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	if !u.InUse && len(u.NotChecked) == 0 {
		line("nothing found that uses %q", name)
	}
	for _, c := range u.Channels {
		state := "on"
		if !c.Enabled {
			state = "off"
		}
		line("channel %q (%s) stops delivering", c.Name, state)
		for _, r := range c.Rules {
			line("  alert rule %q of %s", r.Name, r.App)
		}
		if len(c.DeployApps) > 0 {
			line("  deploy notices of %s", strings.Join(c.DeployApps, ", "))
		}
		if len(c.Routes) > 0 {
			line("  alert routes: %s", strings.Join(c.Routes, ", "))
		}
		if len(c.OnCall) > 0 {
			line("  on-call schedules: %s", strings.Join(c.OnCall, ", "))
		}
		if c.DeviceLogin {
			line("  sign-in approval notices")
		}
	}
	if len(u.Channels) > 0 {
		line("  next: move each channel's users to another channel in Notifications, or with: %s channels --help", prog)
	}
	for _, r := range u.InlineRules {
		line("alert rule %q of %s sends through this plugin, give it another channel", r.Name, r.App)
	}
	if u.DNSProvider {
		line("DNS records are written through this plugin, switch back first: %s plugins dns-provider --off", prog)
	}
	for _, s := range u.Servers {
		line("server %q created by this plugin, %s (last confirmed %s): delete it first, or keep the plugin", s.Name, s.Status, s.ConfirmedAt.UTC().Format(time.RFC3339))
	}
	if len(u.Panels) > 0 {
		line("dashboard panels that go away: %s", strings.Join(u.Panels, ", "))
	}
	if len(u.NotChecked) > 0 {
		line("could not check: %s", strings.Join(u.NotChecked, ", "))
	}
}
