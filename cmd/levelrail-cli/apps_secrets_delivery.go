package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

func runAppsSecretsDelivery(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 8e6f80ea7ce2
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps secrets delivery", "print the result as JSON to stdout and nothing else", stderr)
	var file bool
	fs.BoolVar(&file, "file", true, "true to deliver the secret as a read-only file, false as an environment variable")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s apps secrets delivery <name> <key> [--file=true|false] [flags]\n  %[1]s apps secrets delivery <name> [flags]\n\nDelivers one secret variable as a read-only file instead of an environment\nvariable, from the next deploy or restart. With only an app name, lists the\nvariables delivered as files. Never a value.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) != 1 && len(rest) != 2 {
		fs.Usage()
		return exitUsage
	}
	name := rest[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if len(rest) == 1 {
		got, err := client.ListSecretFiles(context.Background(), name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list secret files for app %q: %w", name, err))
		}
		return writeResult(stdout, stderr, of, got, func() {
			if len(got.Keys) == 0 {
				_, _ = fmt.Fprintf(stdout, "app %q receives no secret as a file\n", name)
				return
			}
			_, _ = fmt.Fprintf(stdout, "%s under %s\n", strings.Join(got.Keys, "\n"), got.MountDir)
		})
	}
	key := rest[1]
	if err := client.SetSecretDelivery(context.Background(), name, key, file); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set delivery of secret %q on app %q: %w", key, name, err))
	}
	how := "a file"
	if !file {
		how = "an environment variable"
	}
	return writeResult(stdout, stderr, of, map[string]any{"app": name, "key": key, "file": file}, func() {
		_, _ = fmt.Fprintf(stdout, "secret %q on app %q is delivered as %s from the next deploy or restart\n", key, name, how)
	})
}
