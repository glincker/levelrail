package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runSettingsDashboardURL(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// rev: 516e61783d0e
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, settingsDashboardURLUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, settingsDashboardURLUsage(prog))
		return exitOK
	case "get":
		return runListCommand(prog, args[1:], stdout, stderr, lookupEnv, listCommandParams[dashboardURLResource]{
			cmdLabel:  "settings dashboard-url get",
			jsonUsage: "print the dashboard URL setting as JSON to stdout and nothing else",
			usageText: fmt.Sprintf("Usage:\n  %s settings dashboard-url get [flags]\n\nShows the public dashboard URL.\n\nFlags:\n", prog),
			fetch: func(c *Client, ctx context.Context) (dashboardURLResource, error) {
				return c.GetDashboardURL(ctx)
			},
			errVerb: "get dashboard url",
			print:   printDashboardURLHuman,
		})
	case "set":
		return runSettingsDashboardURLSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "fix":
		return runSettingsDashboardURLFix(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown settings dashboard-url subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, settingsDashboardURLUsage(prog))
		return exitUsage
	}
}

func settingsDashboardURLUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s settings dashboard-url get [flags]
  %[1]s settings dashboard-url set --url URL [--accept-passkey-reset] [--accept-unverified] [flags]
  %[1]s settings dashboard-url fix [flags]

fix switches the URL to https on the primary domain once that domain
answers over https with a valid certificate. It moves passkeys and OAuth
callbacks to the https host.

The public URL operators use to reach the dashboard. Once it is https,
sign-in over plain HTTP is refused (set APP_ALLOW_INSECURE_LOGIN=true on
the control plane to recover). Pass --url "" to clear it.

Passkeys are bound to the host of this URL. Moving to another host stops
the registered ones, so set refuses until you pass --accept-passkey-reset.

An https URL is checked first. For a private name, another port or your own
proxy, which the server cannot check, pass --accept-unverified.
`, prog)
}

func runSettingsDashboardURLSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "settings dashboard-url set", "print the updated setting as JSON to stdout and nothing else", stderr)
	var dashboardURL string
	var acceptReset, acceptUnverified bool
	fs.StringVar(&dashboardURL, "url", "", "public dashboard URL, e.g. https://dash.example.com (empty clears it)")
	fs.BoolVar(&acceptReset, "accept-passkey-reset", false, "save even if registered passkeys stop working and must be added again")
	fs.BoolVar(&acceptUnverified, "accept-unverified", false, "save an https address the server cannot check itself")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s settings dashboard-url set --url URL [--accept-passkey-reset] [--accept-unverified] [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	// An omitted --url must not clear the saved address.
	if !flagWasSet(fs, "url") {
		return reportError(stdout, stderr, jsonOut, newValidationError("--url is required, pass --url \"\" to clear it"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.SaveDashboardURL(context.Background(), apiclient.DashboardURLUpdate{DashboardURL: dashboardURL, AcceptPasskeyReset: acceptReset, AcceptUnverified: acceptUnverified})
	if err != nil {
		var apiErr *apiError
		if !jsonOut && errors.As(err, &apiErr) {
			switch apiErr.Code {
			case apiclient.CodePasskeysWouldStop:
				_, _ = fmt.Fprintln(stderr, "Nothing was saved. To go ahead, run the same command with --accept-passkey-reset.")
			case apiclient.CodeDashboardURLUnverified:
				_, _ = fmt.Fprintln(stderr, "Nothing was saved. To go ahead, run the same command with --accept-unverified.")
			}
		}
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set dashboard url: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printDashboardURLHuman(stdout, res) })
}

func printDashboardURLHuman(out io.Writer, r dashboardURLResource) {
	u := r.DashboardURL
	if u == "" {
		u = "(not set)"
	}
	_, _ = fmt.Fprintf(out, "dashboard_url: %s\n", u)
}

const dashboardHTTPSFixID = "settings.dashboard_url.https"

func runSettingsDashboardURLFix(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "settings dashboard-url fix", "print the fix result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s settings dashboard-url fix [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ApplyFix(context.Background(), dashboardHTTPSFixID, nil)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("fix dashboard url: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", res.Outcome, res.Detail)
	})
}
