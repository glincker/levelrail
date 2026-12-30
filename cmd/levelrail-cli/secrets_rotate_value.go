package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

func runRotationReplace(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps secrets rotation replace", "print the result as JSON to stdout and nothing else", stderr)
	var (
		yes       bool
		apply     bool
		valueFile string
	)
	fs.BoolVar(&yes, "yes", false, "confirm: replace the stored value now")
	fs.BoolVar(&apply, "apply", false, "restart the app now so it gets the new value")
	fs.StringVar(&valueFile, "value-file", "", `file holding the new value, or "-" for stdin. Omit to generate one. Never pass a value as an argument.`)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps secrets rotation replace <name> <key> [--value-file PATH|-] --yes [--apply] [flags]\n\nWrites a new value and keeps the old one as <key>_PREVIOUS for the grace\nwindow. The app gets the value on its next restart; --apply restarts it now.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps secrets rotation replace", "an app name and a key", 2)
	if !ok {
		return exitUsage
	}
	if !yes {
		_, _ = fmt.Fprintln(stderr, "replacing the value changes what the app reads on its next start, pass --yes to confirm")
		return exitUsage
	}
	value := ""
	if valueFile != "" {
		v, err := readSecretFileOrStdin(valueFile)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read new value: %w", err))
		}
		if value = strings.TrimRight(v, "\r\n"); value == "" {
			_, _ = fmt.Fprintln(stderr, "the new value is empty")
			return exitUsage
		}
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	p, err := client.RotateSecretValue(ctx, rest[0], rest[1], value)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rotate %q on app %q: %w", rest[1], rest[0], err))
	}
	if code := writeResult(stdout, stderr, of, p, func() {
		_, _ = fmt.Fprintf(stdout, "secret %q on app %q rotated at %s\n", p.Key, rest[0], p.LastRotatedAt)
	}); code != exitOK {
		return code
	}
	notes := noteWriter(stdout, stderr)
	if !apply {
		_, _ = fmt.Fprintf(notes, "pending: %s picks it up on its next restart; apply now with %s (or pass --apply)\n", rest[0], applyCommand(ctx, client, prog, rest[0]))
		return exitOK
	}
	msg, _, code := restartAfterWrite(ctx, client, prog, rest[0], "", stderr)
	if msg != "" {
		_, _ = fmt.Fprintln(notes, msg)
	}
	return code
}

func runVaultRotateCredential(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "vault rotate-credential", vaultJSONUsage, stderr)
	var credentialFile string
	fs.StringVar(&credentialFile, "credential-file", "", `file holding the new Vault token or AppRole secret ID, or "-" for stdin (required)`)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s vault rotate-credential --credential-file PATH|- [flags]\n\nReplaces the stored Vault credential and keeps the old one for the grace\nwindow. Never shows either value.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if credentialFile == "" {
		_, _ = fmt.Fprintln(stderr, "--credential-file is required")
		return exitUsage
	}
	raw, err := readSecretFileOrStdin(credentialFile)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read new credential: %w", err))
	}
	credential := strings.TrimRight(raw, "\r\n")
	if credential == "" {
		_, _ = fmt.Fprintln(stderr, "the new credential is empty")
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	settings, err := client.RotateVaultCredential(context.Background(), credential)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rotate vault credential: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, settings, func() { printVaultSettings(stdout, settings) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
