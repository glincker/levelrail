package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
)

// parseAppRefSet reads KEY=app.url or KEY=app.internal_url.
func parseAppRefSet(raw string) (key, token string, ok bool) {
	// ref: f1f1c933ac7b
	key, ref, ok := strings.Cut(raw, "=")
	i := strings.LastIndex(ref, ".")
	if !ok || key == "" || i < 1 {
		return "", "", false
	}
	token = spec.AppRefToken(ref[:i], ref[i+1:])
	return key, token, spec.AppRefPattern.FindString(token) == token
}

func runAppsEnvRefs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps env refs", "print the result as JSON", stderr)
	var set string
	fs.StringVar(&set, "set", "", "add a variable pointing at another app, such as API_URL=api.url or API_URL=api.internal_url")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps env refs <name> [--set KEY=app.url] [flags]\n\nLists references to other apps' addresses and what can be referenced. The value follows the target's domain on each deploy.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps env refs", "an app name", 1)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if set != "" {
		key, token, ok := parseAppRefSet(set)
		if !ok {
			return reportError(stdout, stderr, jsonOut, newValidationError("--set must look like KEY=app.url or KEY=app.internal_url"))
		}
		if err := client.SetAppRefVar(ctx, rest[0], key, token); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("set %s on %q: %w", key, rest[0], err))
		}
	}
	res, err := client.ListAppRefs(ctx, rest[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list app references of %q: %w", rest[0], err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		for _, r := range res.Refs {
			_, _ = fmt.Fprintf(stdout, "%s  %s.%s  %s%s\n", r.Key, r.App, r.Field, r.Value, r.Error)
		}
		for _, t := range res.Targets {
			_, _ = fmt.Fprintf(stdout, "available  %s  %s %s\n", t.App, t.URL, t.InternalURL)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	for _, r := range res.Refs {
		if r.Error != "" {
			return exitCheckFailed
		}
	}
	return exitOK
}
