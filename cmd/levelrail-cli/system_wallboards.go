package main

import (
	"context"
	"fmt"
	"io"
)

// runSystemWallboards implements "system wallboards".
func runSystemWallboards(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 7cc2ff2dd7b2
	const label = "system wallboards"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	create := fs.String("create", "", "create a board link with this name")
	days := fs.Int("days", 30, "how long a new link works, 1 to 365")
	revoke := fs.String("revoke", "", "revoke a link by id")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system wallboards [flags]\n\nManages read-only wall board links. Open /wallboard#<token> on the screen.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res any
	var text func()
	if *create != "" {
		link, err := client.CreateWallboard(ctx, *create, *days)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
		res, text = link, func() {
			_, _ = fmt.Fprintf(stdout, "created %s, shown once: /wallboard#%s\n", link.ID, link.Token)
		}
	} else {
		if *revoke != "" {
			if err := client.RevokeWallboard(ctx, *revoke); err != nil {
				return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
			}
		}
		list, err := client.ListWallboards(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
		res, text = list, func() {
			for _, l := range list.Links {
				_, _ = fmt.Fprintf(stdout, "%s  %s  expires %s\n", l.ID, l.Name, l.ExpiresAt)
			}
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, res, text); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
