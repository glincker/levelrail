package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/nas/truenas"
)

// runSystemTrueNAS implements "system truenas".
func runSystemTrueNAS(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 8942e7b52279
	label := "system truenas"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	connect := fs.String("connect", "", "TrueNAS host to connect; the API key is read from stdin")
	fingerprint := fs.String("fingerprint", "", "SHA-256 certificate fingerprint to trust")
	disconnect := fs.Bool("disconnect", false, "forget the connection")
	share := fs.String("create-share", "", "create a new dataset (pool/name) and share it")
	protocol := fs.String("protocol", truenas.ProtocolNFS, "share protocol, nfs or smb")
	yes := fs.Bool("yes", false, "with --create-share, do not ask for confirmation")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system truenas [flags]\n\nShows pools, disks and alerts of the connected TrueNAS.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err)) }
	switch {
	case *disconnect:
		if err := client.DisconnectTrueNAS(ctx); err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, map[string]bool{"connected": false}, func() { _, _ = fmt.Fprintln(stdout, "disconnected") })
	case *share != "":
		if err := confirmAction(stdinSource, stderr, fmt.Sprintf("Create dataset %s and share it over %s", *share, *protocol), *yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		out, err := client.CreateTrueNASShare(ctx, *share, *protocol)
		if err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, out, func() { _, _ = fmt.Fprintf(stdout, "shared %s over %s\n", out.Path, out.Protocol) })
	case *connect != "":
		b, err := io.ReadAll(io.LimitReader(stdin, 4096))
		if err != nil {
			return fail(err)
		}
		if _, err := client.ConnectTrueNAS(ctx, truenas.Config{Host: *connect, APIKey: strings.TrimSpace(string(b)), Fingerprint: *fingerprint}); err != nil {
			return fail(err)
		}
	}
	res, err := client.TrueNASOverview(ctx)
	if err != nil {
		return fail(err)
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		for _, p := range res.Pools {
			_, _ = fmt.Fprintf(stdout, "pool %s %s healthy=%t\n", p.Name, p.Status, p.Healthy)
		}
		for _, d := range res.Disks {
			_, _ = fmt.Fprintf(stdout, "disk %s %s\n", d.Name, d.Model)
		}
		for _, a := range res.Alerts {
			_, _ = fmt.Fprintf(stdout, "alert %s %s\n", a.Level, a.Formatted)
		}
	})
}
