package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSystemDBSpace implements "system db-space" and "system db-space compact [--force]".
func runSystemDBSpace(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// build: 7336dbcea893
	compact := len(args) > 0 && args[0] == "compact"
	label := "system db-space"
	if compact {
		args = args[1:]
		label += " compact"
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	force := fs.Bool("force", false, "compact: run even when little space is free")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s system db-space\n  %[1]s system db-space compact [--force]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if compact {
		res, err := client.CompactDB(ctx, *force)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("compact database: %w", err))
		}
		return finishRender(stdout, stderr, of, res, func() {
			if !res.Compacted {
				_, _ = fmt.Fprintf(stdout, "not compacted: %s\n", res.Reason)
				return
			}
			_, _ = fmt.Fprintf(stdout, "compacted: %d bytes before, %d after\n", res.BytesBefore, res.BytesAfter)
		})
	}
	res, err := client.GetDBSpace(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("database space: %w", err))
	}
	return finishRender(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "total %d bytes, reclaimable %d bytes (%d%% free)\n", res.TotalBytes, res.ReclaimableBytes, res.FreePercent)
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "NAME\tBYTES")
		for _, t := range res.Tables {
			_, _ = fmt.Fprintf(tw, "%s\t%d\n", t.Name, t.Bytes)
		}
		_ = tw.Flush()
		printHistoryTables(stdout, prog, res.History)
		if len(res.Parts) == 0 {
			return
		}
		_, _ = fmt.Fprintln(stdout)
		pw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(pw, "PART\tBYTES\tPRUNE WITH")
		for _, p := range res.Parts {
			prune := p.Fix
			if len(p.CleanupTargets) > 0 {
				prune = "cleanup run " + strings.Join(p.CleanupTargets, ", ")
			} else if p.Fix != "" {
				prune = "system health --fix " + p.Fix
			}
			_, _ = fmt.Fprintf(pw, "%s\t%d\t%s\n", p.ID, p.Bytes, prune)
		}
		_ = pw.Flush()
	})
}

// printHistoryTables shows the history tables and how to clean the ones no rule is cleaning.
func printHistoryTables(stdout io.Writer, prog string, rows []apiclient.HistoryTable) {
	if len(rows) == 0 {
		return
	}
	var uncovered int64
	_, _ = fmt.Fprintln(stdout)
	hw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(hw, "HISTORY\tROWS\tBYTES\tOLDEST\tRULE\tMODE")
	for _, h := range rows {
		oldest := "-"
		if h.Oldest != nil {
			oldest = h.Oldest.Format(time.DateOnly)
		}
		if !h.Covered {
			uncovered += h.Bytes
		}
		_, _ = fmt.Fprintf(hw, "%s\t%d\t%d\t%s\t%s\t%s\n", h.Table, h.Rows, h.Bytes, oldest, h.Target, h.Mode)
	}
	_ = hw.Flush()
	if uncovered > 0 {
		_, _ = fmt.Fprintf(stdout, "%d bytes of history are not being cleaned.\nPreview: %s cleanup preview RULE\nTurn on: %s cleanup mode RULE on\n", uncovered, prog, prog)
	}
}

// runSystemProcesses implements "system processes".
func runSystemProcesses(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "system processes", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system processes\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetSystemProcesses(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("system processes: %w", err))
	}
	return finishRender(stdout, stderr, of, res, func() {
		if !res.Supported {
			_, _ = fmt.Fprintln(stdout, "process table is only available on a Linux control plane host")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "PID\tNAME\tRSS BYTES\tTHREADS")
		for _, p := range res.Processes {
			_, _ = fmt.Fprintf(tw, "%d\t%s\t%d\t%d\n", p.PID, p.Name, p.RSSBytes, p.Threads)
		}
		_ = tw.Flush()
	})
}
