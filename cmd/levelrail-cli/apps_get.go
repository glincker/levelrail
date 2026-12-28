package main

import (
	"context"
	"fmt"
	"io"
)

func runAppsGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps get", "print the app as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps get <name> [flags]\n\nShows one app's current state, including its description and notes.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps get", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	app, err := client.GetApp(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get app %q: %w", name, err))
	}
	notes := fetchAppNotes(context.Background(), client, name)
	res := appGetResult{appResource: app, Description: notes.Description, Owner: notes.Owner, Notes: notes.Notes}
	// Best effort: an older server has no self-heal route.
	if heal, herr := client.GetAppSelfHeal(context.Background(), name); herr == nil {
		res.SelfHeal = &heal
	}

	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		printAppHuman(stdout, app)
		if res.SelfHeal != nil {
			printSelfHeal(stdout, *res.SelfHeal)
		}
		printAppHelpers(stdout, app)
		printAppNotes(stdout, notes.Description, notes.Owner, notes.Notes)
	})
}

func printAppHelpers(w io.Writer, app appResource) {
	if len(app.Helpers) > 0 {
		_, _ = fmt.Fprintln(w, "Init steps and sidecars:")
	}
	for _, h := range app.Helpers {
		line := fmt.Sprintf("  %-7s %s (replica %d): %s", h.Kind, h.Name, h.Replica, h.State)
		if h.ExitCode != nil {
			line += fmt.Sprintf(", exit %d", *h.ExitCode)
		}
		if h.OOMKilled {
			line += ", out of memory"
		}
		if h.RestartCount > 0 {
			line += fmt.Sprintf(", %d restarts", h.RestartCount)
		}
		_, _ = fmt.Fprintln(w, line)
	}
	if app.HelpersNote != "" {
		_, _ = fmt.Fprintln(w, "  "+app.HelpersNote)
	}
}
