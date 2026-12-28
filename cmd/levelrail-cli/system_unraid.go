package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/nas/unraid"
)

// runSystemUnraid implements "system unraid".
func runSystemUnraid(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ea7ff1a93036
	label := "system unraid"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	connect := fs.String("connect", "", "Unraid https URL to connect; the API key is read from stdin")
	fingerprint := fs.String("fingerprint", "", "SHA-256 certificate fingerprint to trust")
	disconnect := fs.Bool("disconnect", false, "forget the connection")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system unraid [flags]\n\nShows the array, parity and shares of the connected Unraid server.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err)) }
	if *disconnect {
		if err := client.DisconnectUnraid(ctx); err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, map[string]bool{"connected": false}, func() { _, _ = fmt.Fprintln(stdout, "disconnected") })
	}
	if *connect != "" {
		b, err := io.ReadAll(io.LimitReader(stdin, 4096))
		if err != nil {
			return fail(err)
		}
		if err := client.ConnectUnraid(ctx, unraid.Config{URL: *connect, APIKey: strings.TrimSpace(string(b)), Fingerprint: *fingerprint}); err != nil {
			return fail(err)
		}
	}
	res, err := client.UnraidStatus(ctx)
	if err != nil {
		return fail(err)
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "array %s, parity check %s\n", res.State, res.Parity.Status)
		for _, p := range res.Problems {
			_, _ = fmt.Fprintf(stdout, "  problem: %s\n", p)
		}
		for _, s := range res.Shares {
			_, _ = fmt.Fprintf(stdout, "  share %s\n", s.Name)
		}
	})
}
