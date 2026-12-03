package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsOpenNetwork implements "apps open-network <app> [--for 1h | --allow-unrestricted | --close | --preview]".
func runAppsOpenNetwork(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 385902abe924
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps open-network", "print the result as JSON to stdout and nothing else", stderr)
	var forFlag time.Duration
	var closeNow, preview, unrestricted bool
	fs.BoolVar(&unrestricted, "allow-unrestricted", false, "confirm opening on a server that cannot limit access, so anyone on the network can reach the app")
	fs.DurationVar(&forFlag, "for", 0, "how long to stay open, for example 30m or 2h (default: the server setting)")
	fs.BoolVar(&closeNow, "close", false, "close the opening now and restore the previous exposure")
	fs.BoolVar(&preview, "preview", false, "show the current opening, or what opening would change")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps open-network <app> [flags]\n\nTemporarily publishes an app on this server's private network address. It is\nplain HTTP and anyone on that network can reach it. The previous exposure is\nrestored when the time is up or with --close.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) != 1 || (closeNow && (preview || forFlag != 0)) {
		fs.Usage()
		return exitUsage
	}
	name := rest[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.AppLANOpen
	var err error
	switch {
	case closeNow:
		res, err = client.CloseAppLAN(ctx, name)
	case preview:
		res, err = client.GetAppLANOpen(ctx, name)
	default:
		var d string
		if forFlag != 0 {
			d = forFlag.String()
		}
		res, err = client.OpenAppLAN(ctx, name, d, unrestricted)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("open-network for app %q: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printAppLANOpen(stdout, prog, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printAppLANWarnings(out io.Writer, r apiclient.AppLANOpen) {
	if r.NATReason != "" {
		_, _ = fmt.Fprintf(out, "warning:  behind NAT: %s\n", r.NATReason)
	}
	if r.Unrestricted {
		_, _ = fmt.Fprintln(out, "warning:  no subnet limit: anyone on this network can reach it over plain HTTP, do not use on public Wi-Fi")
	}
}

func printAppLANOpen(out io.Writer, prog string, r apiclient.AppLANOpen) {
	defer printAppLANWarnings(out, r)
	switch {
	case r.Active:
		_, _ = fmt.Fprintf(out, "open:     %s\nuntil:    %s\n", r.URL, r.ExpiresAt)
		if !r.Ready {
			_, _ = fmt.Fprintf(out, "note:     not answering yet, the container is restarting (check \"%s apps status %s\")\n", prog, r.App)
		}
		_, _ = fmt.Fprintln(out, "warning:  plain HTTP, anyone on this network can reach it")
	case r.Available:
		_, _ = fmt.Fprintf(out, "closed\nwould open: %s (the container restarts)\n", r.URL)
		if r.Unrestricted {
			_, _ = fmt.Fprintln(out, "confirm:  opening needs --allow-unrestricted")
		}
		for _, c := range r.Changes {
			_, _ = fmt.Fprintf(out, "change:     %s %s -> %s\n", c.Kind, c.From, c.To)
		}
	default:
		_, _ = fmt.Fprintf(out, "closed\ncannot open: %s\n", r.Reason)
	}
}
