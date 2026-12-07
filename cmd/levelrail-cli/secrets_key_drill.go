package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runSecretsKeyDrill(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 124f66b4aef6
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets key-drill", "print the report as JSON to stdout and nothing else", stderr)
	candidate := fs.String("candidate", "", "rotation target key file on the server (inside the data or backup directory)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, secretsKeysUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	rep, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.KeyDrillReport, error) {
		return client.KeyDrill(ctx, *candidate, p)
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("key drill: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, rep, func() { printKeyDrillHuman(stdout, rep) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if rep.Failed > 0 {
		return exitCheckFailed
	}
	return exitOK
}

func runSecretsKeyEscrowCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets key-escrow-check", "print the report as JSON to stdout and nothing else", stderr)
	path := fs.String("path", "", "key backup file on the server (default: master.key in the backup directory)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, secretsKeysUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	rep, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.KeyEscrowReport, error) {
		return client.KeyEscrowCheck(context.Background(), *path, p)
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("key escrow check: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, rep, func() { printKeyEscrowHuman(stdout, rep) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !rep.Match {
		return exitCheckFailed
	}
	return exitOK
}

func printKeyDrillHuman(out io.Writer, r apiclient.KeyDrillReport) {
	_, _ = fmt.Fprintf(out, "active key %s: %d values, %d ok, %d failed\n", r.ActiveFingerprint, r.Total, r.OK, r.Failed)
	for _, ns := range r.Namespaces {
		_, _ = fmt.Fprintf(out, "  %-28s %4d ok  %d failed\n", ns.Namespace, ns.OK, ns.Failed)
	}
	for _, n := range r.FailedNames {
		_, _ = fmt.Fprintf(out, "  failed: %s\n", n)
	}
	if c := r.Candidate; c != nil {
		_, _ = fmt.Fprintf(out, "candidate %s: same as active %t, reads %d of %d data keys as stored, rewrap round trip ok for %d\n",
			c.Fingerprint, c.SameAsActive, c.Unwrapped, c.Namespaces, c.RewrapOK)
	}
}

func printKeyEscrowHuman(out io.Writer, r apiclient.KeyEscrowReport) {
	state := "matches the active key"
	if !r.Match {
		state = "does not match: " + r.Problem
	}
	_, _ = fmt.Fprintf(out, "%s: %s (file %s, active %s)\n", r.Path, state, r.Fingerprint, r.ActiveFingerprint)
}
