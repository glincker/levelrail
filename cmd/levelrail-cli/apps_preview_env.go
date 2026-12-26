package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/envrules"
)

func runAppsPreviewEnv(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsPreviewEnvUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsPreviewEnvUsage(prog))
		return exitOK
	case "list":
		return runAPICmd(prog, appsPreviewEnvListCommand(), args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runAppsPreviewEnvSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "clear":
		return runAppsPreviewEnvClear(prog, args[1:], stdout, stderr, lookupEnv)
	case "exclude":
		return runAppsPreviewEnvScope(prog, args[1:], stdout, stderr, lookupEnv, true)
	case "include":
		return runAppsPreviewEnvScope(prog, args[1:], stdout, stderr, lookupEnv, false)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps preview-env subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsPreviewEnvUsage(prog))
		return exitUsage
	}
}

func appsPreviewEnvUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps preview-env list <name> [flags]                       list the env vars kept out of preview environments
  %[1]s apps preview-env set <name> <key> --value VALUE [flags]   declare (or replace) a preview-specific env var override
  %[1]s apps preview-env clear <name> <key> [flags]                remove a preview-specific env var override
  %[1]s apps preview-env exclude <name> <key> [flags]              keep an env var out of preview environments
  %[1]s apps preview-env include <name> <key> [flags]              put an excluded env var back into previews

Declares one env var to take a different value only when a preview
environment is next created from app <name>, replacing whatever that key
would otherwise inherit (a plain value, a secret, or a Vault reference).
Never affects <name>'s own running deploy, only a preview created from it
afterward.

Run "%[1]s apps preview-env <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func appsPreviewEnvListCommand() apiCmd {
	return apiCmd{label: "apps preview-env list", usage: appsPreviewEnvUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			res, err := c.ListAppPreviewEnvExcludes(ctx, pos[0])
			return res, func(w io.Writer) {
				if len(res.Keys) == 0 {
					_, _ = fmt.Fprintf(w, "no env vars are kept out of previews for app %q\n", pos[0])
					return
				}
				for _, k := range res.Keys {
					_, _ = fmt.Fprintln(w, k)
				}
			}, err
		}}
}

func runAppsPreviewEnvSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps preview-env set", "print the resulting {key,value} as JSON to stdout and nothing else", stderr)
	var value string
	fs.StringVar(&value, "value", "", "the preview-specific value for this env var (required)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps preview-env set <name> <key> --value VALUE [flags]\n\nDeclares <key>'s preview-specific value on app <name>.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	cmd := twoArgCmd{prog: prog, cmdLabel: "apps preview-env set", argsLabel: "an app name and an env var key"}
	client, name, key, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, cmd, lookupEnv)
	if !ok {
		return exitCode
	}
	if value == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps preview-env set requires --value\n\n", prog)
		fs.Usage()
		return exitUsage
	}

	result, err := client.SetAppPreviewEnvOverride(context.Background(), name, key, value)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set preview-env %q for app %q: %w", key, name, err))
	}

	printEnvWarnings(stderr, result.Warnings)
	return writeScheduledTaskResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "%s: value=%s\n", result.Key, result.Value)
	})
}

// printEnvWarnings reports the server's non-blocking save warnings on stderr.
func printEnvWarnings(stderr io.Writer, warnings []envrules.Issue) {
	for _, w := range warnings {
		_, _ = fmt.Fprintf(stderr, "warning: %s: %s\n", w.Key, w.Message)
	}
}

func runAppsPreviewEnvClear(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps preview-env clear", "print {\"cleared\": true} as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps preview-env clear <name> <key> [flags]\n\nRemoves <key>'s preview-specific value override from app <name>.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	cmd := twoArgCmd{prog: prog, cmdLabel: "apps preview-env clear", argsLabel: "an app name and an env var key"}
	client, name, key, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, cmd, lookupEnv)
	if !ok {
		return exitCode
	}

	if err := client.ClearAppPreviewEnvOverride(context.Background(), name, key); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("clear preview-env %q for app %q: %w", key, name, err))
	}

	return writeScheduledTaskResult(stdout, stderr, of, map[string]bool{"cleared": true}, func() {
		_, _ = fmt.Fprintf(stdout, "preview-env %q cleared for app %q\n", key, name)
	})
}

func runAppsPreviewEnvScope(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), exclude bool) int {
	verb := "include"
	if exclude {
		verb = "exclude"
	}
	label := "apps preview-env " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <name> <key> [flags]\n\nFlags:\n", prog, label)
		fs.PrintDefaults()
	}
	cmd := twoArgCmd{prog: prog, cmdLabel: label, argsLabel: "an app name and an env var key"}
	client, name, key, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, cmd, lookupEnv)
	if !ok {
		return exitCode
	}
	if err := client.SetAppPreviewEnvExclude(context.Background(), name, key, exclude); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s preview-env %q for app %q: %w", verb, key, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, map[string]bool{"excluded": exclude}, func() {
		_, _ = fmt.Fprintf(stdout, "preview-env %q: %s for app %q\n", key, verb+"d", name)
	})
}
