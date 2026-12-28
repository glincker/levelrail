package main

import (
	"context"
	"fmt"
	"io"
)

func runAuditAnchorKey(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 82d032be926e
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "audit-anchor-key", "print the key as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s audit-anchor-key [flags]\n\nPrints the public key, key id and fingerprint that verify signed audit anchors. No secret is shown.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	k, err := client.AuditAnchorKey(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read anchor key: %w", err))
	}
	return writeResult(stdout, stderr, of, k, func() {
		_, _ = fmt.Fprintf(stdout, "algorithm    %s\nkey id       %s\nfingerprint  %s\npublic key   %s\ninstall id   %s\n", k.Algorithm, k.KeyID, k.Fingerprint, k.PublicKey, k.InstallID)
	})
}
