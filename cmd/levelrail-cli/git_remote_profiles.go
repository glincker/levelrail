package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runGitRemoteProfiles(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 566e168bd0ad
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "git remote profiles", "print the selected and available profiles as JSON to stdout and nothing else", stderr)
	setFlag := fs.String("set", "", "comma separated compose profiles to enable, replacing the current choice")
	clearFlag := fs.Bool("clear", false, "turn every profile off")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s git remote profiles <app> [flags]\n\nShows or chooses which compose profiles a deploy from git starts, for git push\nand a connected repository alike. Services of a profile you turn off are\nremoved on the next deploy.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "git remote profiles", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == "set" })
	if set && *clearFlag {
		return reportError(stdout, stderr, jsonOut, errors.New("usage: --set and --clear cannot be combined"))
	}
	var want []string
	for _, p := range strings.Split(*setFlag, ",") {
		if p = strings.TrimSpace(p); p != "" {
			want = append(want, p)
		}
	}
	// An empty --set is more often an unset variable than a wish to remove services.
	if set && len(want) == 0 {
		return reportError(stdout, stderr, jsonOut, errors.New("usage: --set needs at least one profile, use --clear to turn every profile off"))
	}
	ctx := context.Background()
	var res apiclient.ComposeProfiles
	var err error
	if set || *clearFlag {
		res, err = client.SetComposeProfiles(ctx, name, want)
	} else {
		res, err = client.GetComposeProfiles(ctx, name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("compose profiles of app %q: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		list := func(v []string) string {
			if len(v) == 0 {
				return "none"
			}
			return strings.Join(v, ", ")
		}
		_, _ = fmt.Fprintf(stdout, "enabled:   %s\ndeclared:  %s\n", list(res.Selected), list(res.Available))
		for _, p := range res.Selected {
			if !slices.Contains(res.Available, p) {
				_, _ = fmt.Fprintf(stdout, "note: the last deployed compose file has no profile %q\n", p)
			}
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
