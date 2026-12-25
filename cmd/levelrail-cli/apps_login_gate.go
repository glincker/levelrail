package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsLoginGateUsage(prog string) string {
	// ref: 61aee657db73
	return fmt.Sprintf(`Usage:
  %[1]s apps login-gate get <name> [flags]                      show whether the app asks visitors to sign in
  %[1]s apps login-gate enable <name> [--allow WHO] [flags]     put this installation's sign-in in front of every domain
  %[1]s apps login-gate disable <name> [flags]                  make the app public again

--allow is app_viewers (anyone who can see this app, the default) or admins.
A domain with its own auth gate keeps its own rules.

%[2]s`, prog, commonFlagsHelp)
}

// runAppsLoginGate dispatches "apps login-gate get|enable|disable".
func runAppsLoginGate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsLoginGateUsage(prog))
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsLoginGateUsage(prog))
		return exitOK
	case "get", "enable", "disable":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps login-gate subcommand %q\n\n", prog, verb)
		_, _ = fmt.Fprint(stderr, appsLoginGateUsage(prog))
		return exitUsage
	}
	label := "apps login-gate " + verb
	var allow *string
	c, code, ok := parseCLICall(prog, label, appsLoginGateUsage(prog), args[1:], stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		if verb == "enable" {
			allow = fs.String("allow", "", "app_viewers or admins")
		}
	})
	if !ok {
		return code
	}
	app, ok := requireOneArg(c.fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	var res apiclient.AppLoginGateResource
	var err error
	if verb == "get" {
		res, err = c.client.GetAppLoginGate(ctx, app)
	} else {
		req := apiclient.SetAppLoginGateRequest{Enabled: verb == "enable"}
		if allow != nil {
			req.Allow = *allow
		}
		res, err = c.client.SetAppLoginGate(ctx, app, req)
	}
	if err != nil {
		return c.fail(fmt.Errorf("login gate for %q: %w", app, err))
	}
	return c.render(res, func() { printAppLoginGate(c.stdout, res) })
}

func printAppLoginGate(w io.Writer, g apiclient.AppLoginGateResource) {
	state := "off"
	if g.Enabled {
		state = "on, allowing " + g.Allow
	}
	if g.InheritedFrom != "" {
		state += " (inherited from " + g.InheritedFrom + ")"
	}
	_, _ = fmt.Fprintf(w, "%s: sign-in %s\n", g.App, state)
	if g.SetupHold {
		_, _ = fmt.Fprintln(w, "closed until its setup is done: open it with templates login --release")
	}
	if len(g.Domains) > 0 {
		_, _ = fmt.Fprintf(w, "domains: %s\n", strings.Join(g.Domains, ", "))
	}
	for _, warning := range g.Warnings {
		_, _ = fmt.Fprintf(w, "warning: %s\n", warning)
	}
}
