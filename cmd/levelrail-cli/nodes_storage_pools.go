package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

// runNodesStoragePools implements "nodes storage-pools".
func runNodesStoragePools(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b4c3a15a9c25
	const label = "nodes storage-pools"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	scrub := fs.String("scrub", "", "start a scrub of this pool name or mount path")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes storage-pools <node-id> [--scrub tank] [flags]\n\nShows ZFS pools and Btrfs filesystems.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		if fs.Parse(args) == nil {
			fs.Usage()
		}
		return exitUsage
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	res, err := client.ListStoragePools(ctx, args[0])
	if err == nil && *scrub != "" {
		kind := ""
		for _, p := range res.Pools {
			if p.Name == *scrub {
				kind = p.Kind
			}
		}
		err = client.ScrubStoragePool(ctx, args[0], kind, *scrub)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if !res.Supported {
			_, _ = fmt.Fprintln(stdout, "storage pools are read on the control plane server only")
			return
		}
		if len(res.Pools) == 0 {
			_, _ = fmt.Fprintln(stdout, "no ZFS or Btrfs pools found on this server")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "POOL\tTYPE\tSTATE\tERRORS\tUSED GIB\tSIZE GIB\tSCRUB")
		for _, p := range res.Pools {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\t%s\n", p.Name, p.Kind, p.State, p.Errors, p.UsedBytes>>30, p.SizeBytes>>30, p.Scrub)
		}
		_ = tw.Flush()
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
