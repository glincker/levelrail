package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/nodemove"
)

// runNodesDrain implements "nodes drain <id> [--target ID] [--wait]": the
// server cordons the node and moves everything off one verified move at a
// time. --wait polls until the drain finishes and exits non-zero on failure.
func runNodesDrain(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes drain", "print the drain as JSON to stdout and nothing else", stderr)
	var target, zone string
	var minAvailable int
	var wait, dryRun bool
	var timeout, interval time.Duration
	fs.StringVar(&target, "target", "", "node id to move everything to (default: the scheduler spreads)")
	fs.StringVar(&zone, "zone", "", "drain every node in this zone one at a time (no node id)")
	fs.IntVar(&minAvailable, "min-available", 1, "with --zone, stop unless this many nodes outside the zone stay online")
	fs.BoolVar(&wait, "wait", false, "wait until the drain finishes")
	fs.BoolVar(&dryRun, "dry-run", false, "show where every app and database would move, and what cannot, without changing anything")
	fs.DurationVar(&timeout, "timeout", 30*time.Minute, "how long --wait waits")
	fs.DurationVar(&interval, "poll-interval", 3*time.Second, "how often --wait polls")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesDrainUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if zone != "" {
		if fs.NArg() != 0 {
			_, _ = fmt.Fprintln(stderr, "--zone takes no node id")
			return exitUsage
		}
		return runRollingZoneDrain(ctx, client, zone, minAvailable, dryRun, timeout, interval, jsonOut, stdout, stderr)
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes drain", "node id")
	if !ok {
		return exitUsage
	}

	if dryRun {
		p, err := client.GetNodeDrainPlan(ctx, id, target)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview drain of node %q: %w", id, err))
		}
		if err := renderResult(stdout, of.Format, of.Query, p, func() { printDrainPreview(stdout, prog, p) }); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}

	d, err := client.StartNodeDrain(ctx, id, target)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("drain node %q: %w", id, err))
	}
	if wait {
		d, err = pollUntil(ctx, timeout, interval, d, func(ctx context.Context) (apiclient.NodeDrainResource, error) {
			return client.GetNodeDrain(ctx, d.ID)
		}, apiclient.NodeDrainResource.Done)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for drain %s: %w", d.ID, err))
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, d, func() {
		printDrainHuman(stdout, d, wait)
		if wait && len(d.Moves) > 0 {
			_, _ = fmt.Fprintf(stdout, "after maintenance, undo with: %s nodes undrain %s --bring-back\n", prog, d.NodeID)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if d.Status == "failed" {
		return exitAPIError
	}
	return exitOK
}

// runRollingZoneDrain drains a zone one node at a time, waiting for each
// drain to finish and stopping at the first failure so the rest stay serving.
func runRollingZoneDrain(ctx context.Context, client *apiclient.Client, zone string, minAvailable int, dryRun bool, timeout, interval time.Duration, jsonOut bool, stdout, stderr io.Writer) int {
	z, err := client.GetZones(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list zones: %w", err))
	}
	var group, others []nodemove.RollingNode
	for _, n := range z.Nodes {
		rn := nodemove.RollingNode{ID: n.NodeID, Online: n.Online, Schedulable: true, Workloads: n.Workloads}
		if n.Zone == zone {
			group = append(group, rn)
		} else {
			others = append(others, rn)
		}
	}
	order, err := nodemove.RollingDrainOrder(group, others, minAvailable)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rolling drain of zone %q: %w", zone, err))
	}
	if dryRun {
		_, _ = fmt.Fprintf(stdout, "dry run: zone %s would drain %d node(s) in this order; nothing changed\n", zone, len(order))
		for i, id := range order {
			_, _ = fmt.Fprintf(stdout, "  %d. %s\n", i+1, id)
		}
		return exitOK
	}
	for i, id := range order {
		d, err := client.StartNodeDrain(ctx, id, "")
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("drain node %q (%d of %d): %w", id, i+1, len(order), err))
		}
		d, err = pollUntil(ctx, timeout, interval, d, func(ctx context.Context) (apiclient.NodeDrainResource, error) {
			return client.GetNodeDrain(ctx, d.ID)
		}, apiclient.NodeDrainResource.Done)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for drain %s: %w", d.ID, err))
		}
		printDrainHuman(stdout, d, true)
		if d.Status != "succeeded" {
			_, _ = fmt.Fprintf(stderr, "stopping: drain of %s ended %s, %d node(s) not drained\n", id, d.Status, len(order)-i-1)
			return exitAPIError
		}
	}
	return exitOK
}

func printDrainPreview(out io.Writer, prog string, p apiclient.NodeDrainPlan) {
	_, _ = fmt.Fprintf(out, "dry run: draining node %s would move %d item(s) and leave %d; nothing changed\n", p.NodeID, p.Moves, p.Stays)
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tNAME\tMOVES TO")
	for _, it := range p.Items {
		to := "stays: " + it.Reason
		if it.TargetNode != nil {
			to = it.TargetNode.Name
			if it.Method != "" {
				to += " (" + it.Method + ")"
			}
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", it.Kind, it.Name, to)
	}
	_ = tw.Flush()
	if p.Stays == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "\nnext, for what stays:")
	for _, it := range p.Items {
		if it.TargetNode == nil {
			_, _ = fmt.Fprintf(out, "  %s %s\n", prog, drainStayCommand(it))
		}
	}
}

// drainStayCommand is the next command for an item a drain leaves behind, chosen from its reason.
func drainStayCommand(it apiclient.NodeDrainPlanItem) string {
	switch {
	case it.Kind == "model":
		return "models delete " + it.Name
	case it.Kind == "database_copy" || strings.Contains(it.Reason, "read copies"):
		return "databases copies list " + it.Name
	case strings.Contains(it.Reason, "mesh networking"):
		return "nodes mesh"
	case strings.Contains(it.Reason, "an upgrade is running"):
		return "databases get " + it.Name
	case it.Kind == "database":
		return "databases set-node " + it.Name + " <node-id> --dry-run"
	default:
		return "apps set-node " + it.Name + " <node-id> --with-volumes --dry-run"
	}
}

func printDrainHuman(out io.Writer, d apiclient.NodeDrainResource, waited bool) {
	_, _ = fmt.Fprintf(out, "drain %s of node %s: %s\n", d.ID, d.NodeID, d.Status)
	if d.Status == "running" && !waited {
		_, _ = fmt.Fprintln(out, "the node is cordoned; follow progress with: nodes drains "+d.NodeID)
	}
	if len(d.Moves) > 0 {
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "KIND\tNAME\tTO\tSTATUS\tPHASE")
		for _, m := range d.Moves {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", m.Kind, m.Resource, nodeLabel(m.ToNodeID), m.Status, m.Phase)
		}
		_ = tw.Flush()
	}
	for _, b := range d.Blocked {
		_, _ = fmt.Fprintf(out, "blocked: %s %s: %s\n", b.Kind, b.Name, b.Reason)
	}
	if d.Error != "" {
		_, _ = fmt.Fprintf(out, "error: %s\n", d.Error)
	}
}

func nodeLabel(id string) string {
	if id == "" {
		return "(local)"
	}
	return id
}

// pollUntil re-reads a resource until done reports true or timeout passes.
func pollUntil[T any](ctx context.Context, timeout, interval time.Duration, cur T, get func(context.Context) (T, error), done func(T) bool) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for !done(cur) {
		select {
		case <-ctx.Done():
			return cur, fmt.Errorf("still running after %s", timeout)
		case <-time.After(interval):
		}
		next, err := get(ctx)
		if err != nil {
			return cur, err
		}
		cur = next
	}
	return cur, nil
}

func nodesDrainUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes drain <id> [--target NODE-ID] [--wait] [flags]
  %[1]s nodes drain --zone ZONE [--min-available N] [--dry-run] [flags]

Cordons <id>, then moves every database and then every app off it, one
at a time. Each move is staged on the target and verified ready before
the source stops; stateful resources are stopped, their volumes copied,
and started on the target. Apps follow their database's node when it is
eligible. The drain stops at the first move that fails (that move rolls
back) and leaves the node cordoned. The old data stays on <id>.

Left in place and reported as blocked: models, read copies, databases with
read copies, unfinished branches, databases being upgraded, and GPU apps no
node can host. --dry-run lists them with the reason before anything moves.

Flags:
  --target string          node id to move everything to (default: the scheduler spreads)
  --zone string            drain every node in a zone one at a time, stopping at the first failure
  --min-available int      with --zone, refuse unless this many nodes outside the zone stay online (default 1)
  --dry-run                list what would move, change nothing
  --wait                   wait until the drain finishes, exit non-zero if it fails
  --timeout duration       how long --wait waits (default 30m)
  --poll-interval duration how often --wait polls (default 3s)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the drain as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// runNodesDrains implements "nodes drains <id>": the node's recent drains with their moves.
func runNodesDrains(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes drains", "print drains as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "drains <id>", "Shows a node's recent drains, newest first, with each move."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes drains", "node id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	drains, err := client.ListNodeDrains(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list drains of node %q: %w", id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, drains, func() {
		if len(drains) == 0 {
			_, _ = fmt.Fprintln(stdout, "this node has never been drained")
		}
		for _, d := range drains {
			printDrainHuman(stdout, d, true)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
