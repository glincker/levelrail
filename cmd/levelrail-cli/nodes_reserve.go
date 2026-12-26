package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesReserve implements "nodes reserve list|set|clear": CPU and memory a node keeps back from placement.
func runNodesReserve(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 54efb1bf1391
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes reserve", "print reservations as JSON", stderr)
	var cpu, memMiB int64
	fs.Int64Var(&cpu, "cpu-milli", 0, "CPU to reserve in millicores (set)")
	fs.Int64Var(&memMiB, "memory-mib", 0, "memory to reserve in MiB (set)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "reserve list <id> | set <id> <purpose> [--cpu-milli N] [--memory-mib N] | clear <id> <purpose>",
			"Keeps CPU and memory of a node back from placement under a named purpose, so new apps leave headroom.\nThe total is capped by the nodes.reserve_max_percent setting."))
	}
	// The verb comes first, so flags after it still parse.
	if len(args) == 0 {
		fs.Usage()
		return exitUsage
	}
	verb, rest := args[0], args[1:]
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos := fs.Args()
	need := map[string]int{"list": 1, "set": 2, "clear": 2}[verb]
	if need == 0 || len(pos) != need {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.NodeReservations
	var err error
	switch verb {
	case "list":
		res, err = client.ListNodeReservations(ctx, pos[0])
	case "set":
		memBytes := memMiB * bytesPerMiB
		// The PUT replaces the reservation, so keep the amount not passed.
		if anyUnset(fs, "cpu-milli", "memory-mib") {
			stored, lerr := client.ListNodeReservations(ctx, pos[0])
			if lerr != nil {
				return reportError(stdout, stderr, jsonOut, fmt.Errorf("read reservations of node %q: %w", pos[0], lerr))
			}
			for _, cur := range stored.Reservations {
				if cur.Purpose != pos[1] {
					continue
				}
				if !flagWasSet(fs, "cpu-milli") {
					cpu = cur.CPUMilli
				}
				if !flagWasSet(fs, "memory-mib") {
					memBytes = cur.MemoryBytes
				}
			}
		}
		res, err = client.SetNodeReservation(ctx, pos[0], pos[1], cpu, memBytes)
	case "clear":
		if err = client.ClearNodeReservation(ctx, pos[0], pos[1]); err == nil {
			res, err = client.ListNodeReservations(ctx, pos[0])
		}
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("node reserve %s %q: %w", verb, pos[0], err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printNodeReservations(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printNodeReservations(w io.Writer, res apiclient.NodeReservations) {
	if len(res.Reservations) == 0 {
		_, _ = fmt.Fprintln(w, "no reservations")
		return
	}
	for _, r := range res.Reservations {
		_, _ = fmt.Fprintf(w, "  %s\t%dm CPU\t%d MiB\n", r.Purpose, r.CPUMilli, r.MemoryBytes/bytesPerMiB)
	}
	_, _ = fmt.Fprintf(w, "total %dm CPU, %d MiB (limit %d%% of the node)\n", res.CPUMilli, res.MemoryBytes/bytesPerMiB, res.MaxPercent)
}
