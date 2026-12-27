package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesMaintenance implements "nodes maintenance list|add|remove": scheduled windows that cordon a node and mute its alerts.
func runNodesMaintenance(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: dc2c26cff124
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes maintenance", "print windows as JSON", stderr)
	var startS, endS, reason string
	var length time.Duration
	var weekly, drain bool
	fs.StringVar(&startS, "start", "", "window start as RFC 3339 (add; default now)")
	fs.StringVar(&endS, "end", "", "window end as RFC 3339 (add; or use --for)")
	fs.DurationVar(&length, "for", 0, "window length such as 2h (add; or use --end)")
	fs.StringVar(&reason, "reason", "", "why the node is in maintenance (add)")
	fs.BoolVar(&weekly, "weekly", false, "repeat the window every week (add)")
	fs.BoolVar(&drain, "drain", false, "move workloads off the node when the window starts (add)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "maintenance list [<id>] | add <id> [--start T] (--end T | --for D) [--reason R] [--weekly] [--drain] | remove <id> <window-id>",
			"Schedules maintenance on a node. While a window is open the node takes no new placements and its alerts are muted;\nthe cordon is lifted at the end only if the window set it. --drain also moves workloads off at the start."))
	}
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
	valid := map[string]bool{"list": len(pos) <= 1, "add": len(pos) == 1, "remove": len(pos) == 2}
	if !valid[verb] {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.NodeMaintenanceList
	var err error
	switch verb {
	case "list":
		if len(pos) == 1 {
			res, err = client.ListNodeMaintenance(ctx, pos[0])
		} else {
			res, err = client.ListAllMaintenance(ctx)
		}
	case "add":
		var req apiclient.NodeMaintenanceRequest
		if req, err = buildMaintenanceRequest(startS, endS, length, reason, weekly, drain, time.Now()); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitUsage
		}
		var w apiclient.NodeMaintenanceWindow
		if w, err = client.AddNodeMaintenance(ctx, pos[0], req); err == nil {
			res.Windows = []apiclient.NodeMaintenanceWindow{w}
		}
	case "remove":
		if err = client.RemoveNodeMaintenance(ctx, pos[0], pos[1]); err == nil {
			res, err = client.ListNodeMaintenance(ctx, pos[0])
		}
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("nodes maintenance %s: %w", verb, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		node := "<id>"
		if len(pos) > 0 {
			node = pos[0]
		}
		printNodeMaintenance(stdout, res, fmt.Sprintf("%s nodes maintenance add %s --for 2h", prog, node))
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func buildMaintenanceRequest(startS, endS string, length time.Duration, reason string, weekly, drain bool, now time.Time) (apiclient.NodeMaintenanceRequest, error) {
	req := apiclient.NodeMaintenanceRequest{StartsAt: now.UTC(), Reason: reason, Weekly: weekly, Drain: drain}
	var err error
	if startS != "" {
		if req.StartsAt, err = time.Parse(time.RFC3339, startS); err != nil {
			return req, fmt.Errorf("--start must be RFC 3339: %w", err)
		}
	}
	switch {
	case endS != "" && length > 0:
		return req, fmt.Errorf("use --end or --for, not both")
	case endS != "":
		if req.EndsAt, err = time.Parse(time.RFC3339, endS); err != nil {
			return req, fmt.Errorf("--end must be RFC 3339: %w", err)
		}
	case length > 0:
		req.EndsAt = req.StartsAt.Add(length)
	default:
		return req, fmt.Errorf("give --end or --for")
	}
	return req, nil
}

func printNodeMaintenance(w io.Writer, res apiclient.NodeMaintenanceList, addCmd string) {
	if len(res.Windows) == 0 {
		_, _ = fmt.Fprintf(w, "no maintenance windows\nAdd one with `%s`.\n", addCmd)
		return
	}
	for _, m := range res.Windows {
		flags := ""
		if m.Weekly {
			flags += " weekly"
		}
		if m.Drain {
			flags += " drain"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s to %s\t%s%s\t%s\n", m.ID, m.NodeID, m.StartsAt.Format(time.RFC3339), m.EndsAt.Format(time.RFC3339), m.State, flags, m.Reason)
	}
}
