package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/glincker/levelrail/internal/apiclient"
)

type envNoteResult struct {
	App  string `json:"app"`
	Key  string `json:"key"`
	Note string `json:"note"`
}

func runAppsEnvNote(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps env note", "print the result as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps env note <name> <KEY> <text> [flags]\n\nSays what a variable is and where to get it. \"apps env list\" and the\ndashboard show the note to anyone who can see the app, so never put the\nvalue in it. An empty text (\"\") removes the note.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) != 3 {
		_, _ = fmt.Fprintf(stderr, "%s: apps env note needs an app name, a KEY and the note in quotes\n", prog)
		return exitUsage
	}
	name, key := rest[0], rest[1]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	saved, err := client.SetEnvNote(context.Background(), name, key, rest[2])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set note on %s of app %q: %w", key, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, envNoteResult{App: name, Key: key, Note: saved.Note}, func() {
		if saved.Note == "" {
			_, _ = fmt.Fprintf(stdout, "removed the note on %s\n", key)
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", key, saved.Note)
	})
}

// envNotesOrWarn returns the app's notes. An older server has none, and any other failure must not hide the list.
func envNotesOrWarn(ctx context.Context, client *Client, prog, app string, stderr io.Writer) map[string]string {
	res, err := client.ListEnvNotes(ctx, app)
	if err == nil {
		return res.Notes
	}
	var ae *apiclient.APIError
	if !errors.As(err, &ae) || (ae.StatusCode != http.StatusNotFound && ae.StatusCode != http.StatusNotImplemented) {
		_, _ = fmt.Fprintf(stderr, "%s: could not read variable notes: %v\n", prog, err)
	}
	return nil
}
