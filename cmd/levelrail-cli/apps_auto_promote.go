package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsAutoPromote is "apps auto-promote <app> [on|off|status]".
func runAppsAutoPromote(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 5414b323da30
	mode := ""
	rest := make([]string, 0, len(args))
	for _, a := range args {
		if mode == "" && (a == "on" || a == "off" || a == "status") && len(rest) > 0 {
			mode = a
			continue
		}
		rest = append(rest, a)
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps auto-promote", "print the auto-promote state as JSON to stdout and nothing else", stderr)
	target := fs.String("target", "", "app in the next environment to promote to, needed when more than one is tagged with it (with on)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps auto-promote <app> [on|off|status] [flags]\n\nPromotes each new release to the next environment once it has stayed healthy for the soak time. A protected target gets an approval request instead of a deploy.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps auto-promote", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	var res apiclient.AutoPromoteResource
	var err error
	if mode == "on" || mode == "off" {
		res, err = client.SetAutoPromote(context.Background(), name, mode == "on", *target)
	} else {
		res, err = client.GetAutoPromote(context.Background(), name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("auto-promote for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printAutoPromote(stdout, res) })
}

func printAutoPromote(w io.Writer, r apiclient.AutoPromoteResource) {
	if !r.Enabled {
		_, _ = fmt.Fprintln(w, "Auto-promote: off")
	} else {
		mode := "deploys directly"
		if r.NeedsApproval {
			mode = "asks for approval"
		}
		_, _ = fmt.Fprintf(w, "Auto-promote: on, to %s (%s)\n", r.TargetApp, mode)
		if r.Soak != nil {
			_, _ = fmt.Fprintf(w, "Soak: %ds of %ds healthy\n", min(r.Soak.HealthySeconds, r.Soak.RequiredSeconds), r.Soak.RequiredSeconds)
		}
		if r.Waiting != "" {
			_, _ = fmt.Fprintf(w, "Waiting: %s %s\n", r.Waiting, r.Detail)
		}
	}
	if l := r.Last; l != nil {
		_, _ = fmt.Fprintf(w, "Last: %s to %s, %s %s %s\n", l.At, l.TargetApp, l.Result, l.ApprovalStatus, l.Detail)
	}
}
