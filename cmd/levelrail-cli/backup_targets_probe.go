package main

import (
	"context"
	"fmt"
	"io"
)

func runBackupTargetsProbe(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets probe", "print the probe result as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s backup-targets probe <id|name> [flags]\n\nShows whether a target answers, how fast, and its free space when the provider reports it.\n\nFlags:\n", prog))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	ref, ok := requireOneArg(fs, stderr, prog, "backup-targets probe", "backup target id or name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	id := ref
	// A list that cannot be read leaves the value for the server to judge.
	if !refBackupTarget.idShape.MatchString(ref) {
		if refs, err := refBackupTarget.list(ctx, client); err == nil && len(refs) > 0 {
			if id, err = matchRef("target", refBackupTarget.noun, ref, refs, stderr); err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
		}
	}

	res, err := client.ProbeBackupTarget(ctx, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("probe backup target %q: %w", ref, err))
	}
	code := writeResult(stdout, stderr, of, res, func() {
		free := "unknown"
		if res.FreeBytes != nil {
			free = humanBytes(*res.FreeBytes)
		}
		_, _ = fmt.Fprintf(stdout, "ok: %t\nlatency: %d ms\nfree: %s\n", res.OK, res.LatencyMs, free)
		if !res.OK {
			_, _ = fmt.Fprintf(stdout, "see which step fails: %s backup-targets drill %s\n", prog, id)
		}
	})
	if code == exitOK && !res.OK {
		return exitCheckFailed
	}
	return code
}
