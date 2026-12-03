package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSettingsIngressDefaultApp implements "settings ingress default-app show|set|clear".
func runSettingsIngressDefaultApp(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 88f39b01e2d8
	verb, app := "show", ""
	if len(args) > 0 && (args[0] == "show" || args[0] == "set" || args[0] == "clear") {
		verb, args = args[0], args[1:]
	}
	if verb == "set" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		app, args = args[0], args[1:]
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "settings ingress default-app "+verb, "print the result as JSON to stdout and nothing else", stderr)
	confirm := fs.Bool("confirm-weakening", false, "required to set an app, which exposes it to anyone who requests the server's address")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s settings ingress default-app [show] [flags]\n  %[1]s settings ingress default-app set APP --confirm-weakening [flags]\n  %[1]s settings ingress default-app clear [flags]\n\nThe default app answers requests for the server's IP address and for hostnames\nnothing else claims, on the built-in proxy's ports 80 and 443. Other hostnames,\nincluding the dashboard's, are never taken over, and the access controls on the\napp's domains apply. It is off by default, applies without a restart, and set is\nundone if the ingress does not apply it. Several apps on their own sslip.io names\nalready work without this.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if verb == "set" && app == "" {
		app = fs.Arg(0)
	}
	if (verb == "set" && app == "") || (verb != "set" && fs.NArg() > 0) {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.DefaultAppResource
	var err error
	switch verb {
	case "set":
		res, err = client.SetDefaultApp(ctx, apiclient.DefaultAppRequest{App: app, ConfirmWeakening: *confirm})
	case "clear":
		res, err = client.ClearDefaultApp(ctx)
	default:
		res, err = client.GetDefaultApp(ctx)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("default app %s: %w", verb, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printDefaultAppHuman(stdout, res) })
}

func printDefaultAppHuman(w io.Writer, r apiclient.DefaultAppResource) {
	if r.App == "" {
		_, _ = fmt.Fprintln(w, "default app: off (unmatched requests get the usual page)")
		if r.Reason != "" {
			_, _ = fmt.Fprintf(w, "note:        %s\n", r.Reason)
		}
		return
	}
	_, _ = fmt.Fprintf(w, "default app: %s (source: %s)\nrouted:      %v\n", r.App, r.Source, r.Routed)
	if r.Reason != "" {
		_, _ = fmt.Fprintf(w, "reason:      %s\n", r.Reason)
	}
	for _, u := range r.URLs {
		_, _ = fmt.Fprintf(w, "url:         %s\n", u)
	}
	if r.Routed && !r.PlainHTTP {
		_, _ = fmt.Fprintln(w, "plain http:  not served, so credentials never travel unencrypted")
	}
	for _, n := range r.Notes {
		_, _ = fmt.Fprintf(w, "note:        %s\n", n)
	}
}
