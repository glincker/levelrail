package main

import (
	"context"
	"fmt"
	"io"
)

// runAuthAccess implements "auth access --user ID|--token-id ID": the effective
// access of another account, computed by the server's own gate logic.
func runAuthAccess(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: cfa97913c977
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "auth access", "print the access matrix as JSON to stdout and nothing else", stderr)
	userID := fs.String("user", "", "user id to inspect")
	tokenID := fs.String("token-id", "", "API token id to inspect")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s auth access --user ID|--token-id ID [flags]\n\nShows per project and app what a user or token can do and why.\nNeeds an instance admin, or a team admin for members of their own team.\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if (*userID == "") == (*tokenID == "") {
		_, _ = fmt.Fprintf(stderr, "%s auth access: pass exactly one of --user or --token-id\n", prog)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.EffectiveAccess(context.Background(), *userID, *tokenID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("auth access: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s %s (%s)\n", res.Subject.Kind, res.Subject.Name, res.Subject.ID)
		for _, p := range res.Projects {
			_, _ = fmt.Fprintf(stdout, "project %s: %s  [%s]\n", p.Name, listOrNone(p.Abilities), p.Why)
			for _, a := range p.Apps {
				_, _ = fmt.Fprintf(stdout, "  app %s: %s\n", a.Name, listOrNone(a.Abilities))
				for _, d := range a.Denied {
					_, _ = fmt.Fprintf(stdout, "    no %s: %s\n", d.Ability, d.Reason)
				}
			}
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
