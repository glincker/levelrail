package main

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func parseBuildArgs(pairs []string) (map[string]string, error) {
	// ref: 8ab7caf71c0a
	out := make(map[string]string, len(pairs))
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || k == "" {
			return nil, newValidationError("--arg wants NAME=value, got %q", p)
		}
		out[k] = v
	}
	return out, nil
}

// runAppsGitSourceBuildArgs is `apps git-source build-args <app>`: show, or replace with --arg and --secret.
func runAppsGitSourceBuildArgs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps git-source build-args", "print the result as JSON", stderr)
	var argFlags, secretFlags repeatedFlag
	fs.Var(&argFlags, "arg", "build argument NAME=value, repeatable (replaces the whole set)")
	fs.Var(&secretFlags, "secret", "name of an app secret to mount into the build, repeatable (replaces the whole set)")
	clearAll := fs.Bool("clear", false, "remove every build argument and build secret")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	app, ok := requireOneArg(fs, stderr, prog, "apps git-source build-args", "app name")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var in apiclient.GitBuildInputs
	var err error
	if *clearAll || len(argFlags) > 0 || len(secretFlags) > 0 {
		parsed, perr := parseBuildArgs(argFlags)
		if perr != nil {
			return reportError(stdout, stderr, jsonOut, perr)
		}
		in, err = client.SetGitBuildInputs(ctx, app, apiclient.GitBuildInputs{Args: parsed, Secrets: secretFlags})
	} else {
		in, err = client.GetGitBuildInputs(ctx, app)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("build arguments of %q: %w", app, err))
	}
	return render(stdout, stderr, of, in, func() {
		if len(in.Args) == 0 && len(in.Secrets) == 0 {
			_, _ = fmt.Fprintln(stdout, "no build arguments or build secrets")
			return
		}
		for _, k := range slices.Sorted(maps.Keys(in.Args)) {
			_, _ = fmt.Fprintf(stdout, "arg    %s=%s\n", k, in.Args[k])
		}
		for _, name := range in.Secrets {
			_, _ = fmt.Fprintf(stdout, "secret %s\n", name)
		}
	})
}
