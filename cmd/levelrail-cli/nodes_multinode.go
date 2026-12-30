package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/placement"
)

// runNodesAdd implements "nodes add": mint a short-lived single-use join
// token and print the one command that enrolls a new server with it.
func runNodesAdd(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes add", "print the token and join commands as JSON", stderr)
	var req apiclient.CreateNodeJoinTokenRequest
	fs.StringVar(&req.NodeName, "name", "", "name the new node enrolls with (lowercase, digits, dashes)")
	fs.StringVar(&req.ControlPlaneAddr, "control-plane", "", "host:port the new server dials (default: the control plane's advertised agent address)")
	fs.BoolVar(&req.Mesh, "mesh", false, "join the WireGuard mesh (needed for cross-node database connections)")
	fs.StringVar(&req.Provider, "provider", "", "provider label (aws, gcp, azure, hetzner, digitalocean, home...); default: the agent auto-detects it from cloud metadata")
	fs.StringVar(&req.Region, "region", "", "region label; default: auto-detected")
	fs.StringVar(&req.Zone, "zone", "", "zone label; default: auto-detected")
	var preflight bool
	var timeout, interval time.Duration
	fs.BoolVar(&preflight, "preflight", false, "after printing the command, wait for the node to join and report its preflight checks (needs --name)")
	fs.DurationVar(&timeout, "timeout", defaultPreflightTimeout, "how long --preflight waits for the node")
	fs.DurationVar(&interval, "poll-interval", defaultPreflightInterval, "how often --preflight polls")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesAddUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if preflight && req.NodeName == "" {
		return usageError(stderr, prog, "--preflight needs --name so the new node can be found")
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	created, err := client.CreateNodeJoinTokenFor(context.Background(), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create join token: %w", err))
	}
	if preflight {
		return addWithPreflight(client, req.NodeName, req.Mesh, created, timeout, interval, of, jsonOut, stdout, stderr)
	}
	return writeResult(stdout, stderr, of, created, func() {
		if created.JoinCommands == nil {
			_, _ = fmt.Fprintf(stdout, "join token (single use, shown once): %s\n", created.Token)
			_, _ = fmt.Fprintln(stdout, "no control plane address is known: pass --control-plane host:port to get a ready command")
			return
		}
		printJoinCommands(stdout, created, installAgentOpts{Name: req.NodeName, Mesh: req.Mesh, Version: agentReleaseVersion(client)})
		_, _ = fmt.Fprintln(stdout, "Then watch it appear with: nodes list, or re-run with --preflight to wait and check it")
	})
}

// runNodesMove implements "nodes move <app|database> <name> [--to NODE] [--wait] [--dry-run]".
func runNodesMove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "project" {
		return runNodesMoveProject(prog, args[1:], stdout, stderr, lookupEnv)
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes move", "print the move as JSON", stderr)
	var to string
	var wait, dryRun bool
	var timeout, interval time.Duration
	fs.BoolVar(&dryRun, "dry-run", false, "show what the move would do and whether it would be refused, changing nothing")
	fs.StringVar(&to, "to", "", "target node id (default: the scheduler picks the least loaded eligible node)")
	fs.BoolVar(&wait, "wait", false, "wait until the move finishes")
	fs.DurationVar(&timeout, "timeout", 15*time.Minute, "how long --wait waits")
	fs.DurationVar(&interval, "poll-interval", 2*time.Second, "how often --wait polls")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesMoveUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, "nodes move", "<app|database> <name>", 2)
	if !ok {
		return exitUsage
	}
	kind, ok := parseMoveKind(pos[0], stderr, prog)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if dryRun {
		return previewMove(ctx, client, kind, pos[1], to, of, jsonOut, stdout, stderr)
	}
	m, err := client.StartMove(ctx, kind, pos[1], to)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("move %s %q: %w", kind, pos[1], err))
	}
	if wait {
		m, err = pollUntil(ctx, timeout, interval, m, func(ctx context.Context) (apiclient.NodeMoveResource, error) {
			return client.GetNodeMove(ctx, m.ID)
		}, apiclient.NodeMoveResource.Done)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for move %s: %w", m.ID, err))
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, m, func() { printMoveHuman(stdout, m) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if m.Status == "failed" || m.Status == "rolled_back" {
		return exitAPIError
	}
	return exitOK
}

// previewMove prints the dry run; a refused move exits non-zero.
func previewMove(ctx context.Context, client *apiclient.Client, kind, name, to string, of outputFlags, jsonOut bool, stdout, stderr io.Writer) int {
	p, err := client.PreviewMove(ctx, kind, name, to)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview move of %s %q: %w", kind, name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, p, func() { printMovePreview(stdout, p) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !p.Allowed {
		return exitAPIError
	}
	return exitOK
}

func printMovePreview(out io.Writer, p apiclient.MovePreview) {
	_, _ = fmt.Fprintf(out, "dry run: %s %s from %s to %s (nothing changed)\n", p.Kind, p.Resource, nodeLabel(p.FromNodeID), nodeLabel(p.ToNodeID))
	if !p.Allowed {
		_, _ = fmt.Fprintf(out, "refused: %s\n", p.Refusal)
		if p.Remedy != "" {
			_, _ = fmt.Fprintf(out, "next: %s\n", p.Remedy)
		}
		if p.Retryable {
			_, _ = fmt.Fprintln(out, "this may clear on its own, for example when the node reconnects")
		}
		return
	}
	downtime := "no"
	if p.Downtime {
		downtime = "yes, stopped while the data is moved"
	}
	_, _ = fmt.Fprintf(out, "method: %s\ndowntime: %s\n", strings.ReplaceAll(p.Method, "_", " "), downtime)
	if len(p.Volumes) > 0 {
		_, _ = fmt.Fprintf(out, "volumes: %s\n", strings.Join(p.Volumes, ", "))
	}
	if p.DataSizeBytes != nil {
		_, _ = fmt.Fprintf(out, "data size: about %d bytes\n", *p.DataSizeBytes)
	}
}

func parseMoveKind(s string, stderr io.Writer, prog string) (string, bool) {
	switch s {
	case "app", "apps":
		return "app", true
	case "database", "databases", "db":
		return "database", true
	}
	_, _ = fmt.Fprintf(stderr, "%s: kind must be app or database, got %q\n", prog, s)
	return "", false
}

func printMoveHuman(out io.Writer, m apiclient.NodeMoveResource) {
	_, _ = fmt.Fprintf(out, "move %s: %s %s from %s to %s: %s (phase %s)\n", m.ID, m.Kind, m.Resource, nodeLabel(m.FromNodeID), nodeLabel(m.ToNodeID), m.Status, m.Phase)
	if m.Method == nodemove.MethodLogical {
		_, _ = fmt.Fprintf(out, "stateful: the CPU architectures differ, so %s is dumped on the source and restored on the target\n", m.Resource)
	} else if m.Stateful {
		_, _ = fmt.Fprintf(out, "stateful: stops on the source, copies %s, then starts on the target\n", strings.Join(m.Volumes, ", "))
	}
	for _, s := range m.Steps {
		line := "  " + s.Phase + ": " + s.Outcome
		if s.Message != "" {
			line += " (" + s.Message + ")"
		}
		_, _ = fmt.Fprintln(out, line)
	}
	printMoveProgress(out, m)
	if m.Error != "" {
		_, _ = fmt.Fprintf(out, "error: %s\n", m.Error)
	}
	printSafetyCopies(out, []apiclient.NodeMoveResource{m})
}

func printMoveProgress(out io.Writer, m apiclient.NodeMoveResource) {
	p := m.Progress
	if p == nil {
		return
	}
	line := "copied " + humanBytes(p.BytesCopied)
	if p.TotalBytes > 0 {
		line += " of " + humanBytes(p.TotalBytes)
	}
	if p.SecondsLeft > 0 {
		line += ", about " + (time.Duration(p.SecondsLeft) * time.Second).String() + " left"
	}
	_, _ = fmt.Fprintf(out, "  %s\n", line)
}

// printSafetyCopies lists volumes that moves left on purpose, so nobody has to find them by hand.
func printSafetyCopies(out io.Writer, moves []apiclient.NodeMoveResource) {
	for _, m := range moves {
		if m.SafetyCopy != "" {
			_, _ = fmt.Fprintf(out, "safety copy: volume %s on %s holds the data %s %s had there before move %s\n", m.SafetyCopy, nodeLabel(m.ToNodeID), m.Kind, m.Resource, m.ID)
		}
	}
}

// runNodesMoves implements "nodes moves [--kind K] [--resource NAME] [--status S]".
func runNodesMoves(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "cancel" {
		return runNodesMovesCancel(prog, args[1:], stdout, stderr, lookupEnv)
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes moves", "print moves as JSON", stderr)
	var kind, resource, status string
	fs.StringVar(&kind, "kind", "", "app or database")
	fs.StringVar(&resource, "resource", "", "app or database name")
	fs.StringVar(&status, "status", "", "running, succeeded, failed or rolled_back")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "moves [--kind K] [--resource NAME] [--status S]", "Lists node moves, newest first."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	moves, err := client.ListNodeMoves(context.Background(), kind, resource, status)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list moves: %w", err))
	}
	return writeResult(stdout, stderr, of, moves, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tKIND\tNAME\tFROM\tTO\tSTATUS\tPHASE\tSTARTED")
		for _, m := range moves {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", m.ID, m.Kind, m.Resource, nodeLabel(m.FromNodeID), nodeLabel(m.ToNodeID), m.Status, m.Phase, m.StartedAt)
		}
		_ = tw.Flush()
		for _, m := range moves {
			if m.Progress != nil {
				_, _ = fmt.Fprintf(stdout, "move %s:\n", m.ID)
				printMoveProgress(stdout, m)
			}
		}
		printSafetyCopies(stdout, moves)
	})
}

// runNodesLabels implements "nodes labels <id> [key=value ...] [--clear]":
// with no pairs it shows the labels, with pairs it replaces them.
func runNodesLabels(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes labels", "print labels as JSON", stderr)
	var clearAll bool
	fs.BoolVar(&clearAll, "clear", false, "remove every label")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "labels <id> [key=value ...] [--clear]", "Shows a node's labels, or replaces them with the given pairs."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() < 1 {
		return usageError(stderr, prog, "nodes labels needs a node id")
	}
	id, pairs := fs.Arg(0), fs.Args()[1:]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.NodeLabels
	var err error
	if len(pairs) == 0 && !clearAll {
		res, err = client.GetNodeLabels(ctx, id)
	} else {
		labels, perr := placement.ParseLabels(pairs)
		if perr != nil {
			return usageError(stderr, prog, fmt.Sprintf("%v", perr))
		}
		res, err = client.SetNodeLabels(ctx, id, labels)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("node labels %q: %w", id, err))
	}
	return writeResult(stdout, stderr, of, res, func() { printKV(stdout, res.Labels, "no labels") })
}

// runNodesLabel implements "nodes label <id> <label>...": it adds to a node's labels where
// "nodes labels" replaces them. A bare amd64 or arm64 sets arch, a bare word sets word=true, and
// a leading "-" removes a key, so a runs_on entry can match.
func runNodesLabel(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes label", "print labels as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "label <id> <amd64|arm64|key[=value]|-key> ...", "Adds labels to a node, keeping the ones it has. A pipeline job's runs_on matches these."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() < 2 {
		return usageError(stderr, prog, "nodes label needs a node id and at least one label")
	}
	id := fs.Arg(0)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	cur, err := client.GetNodeLabels(ctx, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("node labels %q: %w", id, err))
	}
	labels, perr := mergeNodeLabels(cur.Labels, fs.Args()[1:])
	if perr != nil {
		return usageError(stderr, prog, fmt.Sprintf("%v", perr))
	}
	res, err := client.SetNodeLabels(ctx, id, labels)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("node labels %q: %w", id, err))
	}
	return writeResult(stdout, stderr, of, res, func() { printKV(stdout, res.Labels, "no labels") })
}

// mergeNodeLabels applies label arguments on top of the current labels without changing them.
func mergeNodeLabels(cur map[string]string, args []string) (map[string]string, error) {
	out := make(map[string]string, len(cur)+len(args))
	maps.Copy(out, cur)
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "-") && len(a) > 1:
			delete(out, a[1:])
		case a == "amd64" || a == "arm64":
			out["arch"] = a
		case strings.Contains(a, "="):
			m, err := placement.ParseLabels([]string{a})
			if err != nil {
				return nil, err
			}
			maps.Copy(out, m)
		default:
			out[a] = "true"
		}
	}
	if err := placement.ValidateLabels(out); err != nil {
		return nil, err
	}
	return out, nil
}

// runNodesPlacement implements "nodes placement <app|database> <name> [key=value ...] [--clear]".
func runNodesPlacement(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes placement", "print placement as JSON", stderr)
	var clearAll bool
	fs.BoolVar(&clearAll, "clear", false, "remove the node selector")
	var tolerations, tolerationExists repeatedFlag
	var affinityFile string
	var clearRules bool
	fs.Var(&tolerations, "toleration", "tolerate a node taint, key[=value]:Effect (repeatable; no value tolerates by key)")
	fs.Var(&tolerationExists, "toleration-exists", "tolerate every taint with this key (repeatable)")
	fs.StringVar(&affinityFile, "affinity-file", "", "YAML or JSON file with node and workload affinity rules")
	fs.BoolVar(&clearRules, "clear-placement-rules", false, "remove the app's tolerations and affinity")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "placement <app|database> <name> [key=value ...] [--clear] [--toleration key[=value]:Effect] [--toleration-exists key] [--affinity-file path] [--clear-placement-rules]",
			"Shows which nodes an app or database may run on, or sets the node labels it requires.\nApps can also tolerate tainted nodes and carry affinity rules.\nSetting a selector never moves anything; the next move or drain honors it."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() < 2 {
		return usageError(stderr, prog, "nodes placement needs <app|database> <name>")
	}
	kind, ok := parseMoveKind(fs.Arg(0), stderr, prog)
	if !ok {
		return exitUsage
	}
	name, pairs := fs.Arg(1), fs.Args()[2:]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.PlacementResource
	var err error
	rulesSet := len(tolerations)+len(tolerationExists) > 0 || affinityFile != "" || clearRules
	switch {
	case rulesSet:
		var tols *[]placement.Toleration
		var aff *placement.Affinity
		if clearRules {
			empty := []placement.Toleration{}
			tols, aff = &empty, &placement.Affinity{}
		}
		if len(tolerations)+len(tolerationExists) > 0 {
			parsed, perr := parseTolerations(tolerations, tolerationExists)
			if perr != nil {
				return usageError(stderr, prog, fmt.Sprintf("%v", perr))
			}
			tols = &parsed
		}
		if affinityFile != "" {
			var perr error
			if aff, perr = readAffinityFile(affinityFile); perr != nil {
				return usageError(stderr, prog, fmt.Sprintf("%v", perr))
			}
		}
		var sel map[string]string
		if len(pairs) > 0 || clearAll {
			var perr error
			if sel, perr = placement.ParseLabels(pairs); perr != nil {
				return usageError(stderr, prog, fmt.Sprintf("%v", perr))
			}
		}
		res, err = client.SetPlacementRules(ctx, kind, name, sel, tols, aff)
	case len(pairs) == 0 && !clearAll:
		res, err = client.GetPlacement(ctx, kind, name)
	default:
		sel, perr := placement.ParseLabels(pairs)
		if perr != nil {
			return usageError(stderr, prog, fmt.Sprintf("%v", perr))
		}
		res, err = client.SetPlacement(ctx, kind, name, sel)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("placement of %s %q: %w", kind, name, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s %s runs on %s\n", res.Kind, res.Name, nodeLabel(res.NodeID))
		_, _ = fmt.Fprintln(stdout, "node selector:")
		printKV(stdout, res.NodeSelector, "  (none: any node)")
		if len(res.Tolerations) > 0 {
			parts := make([]string, len(res.Tolerations))
			for i, t := range res.Tolerations {
				parts[i] = formatToleration(t)
			}
			_, _ = fmt.Fprintf(stdout, "tolerations: %s\n", strings.Join(parts, ", "))
		}
		if res.Affinity != nil && !res.Affinity.Empty() {
			_, _ = fmt.Fprintln(stdout, "affinity rules: set (see --json for the terms)")
		}
		_, _ = fmt.Fprintf(stdout, "eligible nodes: %s\n", strings.Join(res.Eligible, ", "))
		for _, r := range res.Rejected {
			_, _ = fmt.Fprintf(stdout, "  not %s: %s\n", r.NodeID, r.Reason)
		}
		for _, w := range res.Warnings {
			_, _ = fmt.Fprintf(stdout, "warning: %s\n", w)
		}
	})
}

// runNodesConnectivity implements "nodes connectivity": WireGuard health of every node pair.
func runNodesConnectivity(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes connectivity", "print the pair matrix as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "connectivity", "Shows the WireGuard handshake state of every node pair, as each node sees it.\nRTT is the control plane to server round trip, not the latency between two servers."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetMeshConnectivity(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("mesh connectivity: %w", err))
	}
	bad := false
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		rtt := map[string]string{}
		for _, n := range res.Nodes {
			if n.ControlRTTMS != nil {
				rtt[n.ID] = fmt.Sprintf("%.1fms", *n.ControlRTTMS)
			}
		}
		_, _ = fmt.Fprintln(tw, "A\tB\tSTATUS\tA->B\tB->A\tRTT A\tRTT B\tHINT")
		for _, p := range res.Pairs {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", p.A, p.B, p.Status, p.AToB.State, p.BToA.State,
				cmp.Or(rtt[p.A], "-"), cmp.Or(rtt[p.B], "-"), p.Hint)
		}
		_ = tw.Flush()
		for _, n := range res.Nodes {
			if n.ViewError != "" {
				_, _ = fmt.Fprintf(stdout, "%s: could not read its mesh view: %s\n", n.ID, n.ViewError)
			}
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	for _, p := range res.Pairs {
		bad = bad || p.Status != "ok"
	}
	if bad {
		return exitAPIError
	}
	return exitOK
}

func printKV(out io.Writer, kv map[string]string, empty string) {
	if len(kv) == 0 {
		_, _ = fmt.Fprintln(out, empty)
		return
	}
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		_, _ = fmt.Fprintf(out, "  %s=%s\n", k, kv[k])
	}
}

func nodesAddUsage(prog string) string {
	return nodesSimpleUsage(prog, "add [--name NAME] [--provider P] [--region R] [--zone Z] [--control-plane HOST:PORT] [--mesh] [--preflight]",
		"Mints a single-use join token (15 minutes by default, APP_NODE_JOIN_TOKEN_TTL on the\ncontrol plane changes it) and prints the one command that enrolls a new server.\nProvider, region and zone are detected from the cloud's metadata service when you do\nnot pass them. --preflight (needs --name) then waits for the node to join and prints\neach check with its fix, exiting non-zero if one failed. --timeout (default 10m) and\n--poll-interval (default 3s) control the wait.")
}

func nodesMoveUsage(prog string) string {
	return nodesSimpleUsage(prog, "move <app|database> <name> [--to NODE-ID] [--wait] [--dry-run]",
		"Moves an app or database to another node. A stateless app starts on the target, is\nverified ready, then stops on the source. An app with volumes, or a database, stops,\nhas its volumes copied, then starts on the target. A target that never becomes ready\nrolls the move back. --dry-run only reports the method, downtime, data size and any\nrefusal, and exits non-zero when the move would be refused. --wait exits non-zero when the move fails or rolls back.\n--timeout DURATION bounds how long --wait waits (default 15m); --poll-interval DURATION sets how often it polls (default 2s).\nA whole project moves with \"nodes move project <id> --to NODE-ID\".")
}

func nodesSimpleUsage(prog, synopsis, about string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes %[2]s [flags]

%[3]s

Flags:
  --token string          API token (default: %[4]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[5]s env var, then %[6]s)
  --profile string        named credentials profile to read
  --json                  print JSON to stdout, nothing else
  --output string         output format: json, ndjson, yaml, table, wide, text or name
  --query string          JMESPath expression to filter the result
  -h, --help              show this help
`, prog, synopsis, about, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// addWithPreflight prints the join command, then waits for the node and
// reports its preflight. The token is printed before waiting because it is
// shown only once and the wait can take minutes.
func addWithPreflight(client *apiclient.Client, name string, mesh bool, created apiclient.CreateNodeJoinTokenResponse, timeout, interval time.Duration, of outputFlags, jsonOut bool, stdout, stderr io.Writer) int {
	human := of.Format == "" || of.Format == "table" || of.Format == "text"
	if human && !jsonOut && created.JoinCommands != nil {
		printJoinCommands(stdout, created, installAgentOpts{Name: name, Mesh: mesh, Version: agentReleaseVersion(client)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ob, err := waitForNodeOnboarding(ctx, client, name, interval, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := renderResult(stdout, of.Format, of.Query, ob, func() { printOnboarding(stdout, ob) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if ob.Summary.Fail > 0 {
		return exitAPIError
	}
	return exitOK
}

// printJoinCommands prints the Docker, Podman and binary variants so a Podman
// host is not handed a Docker-only command.
func printJoinCommands(out io.Writer, created apiclient.CreateNodeJoinTokenResponse, opts installAgentOpts) {
	c := created.JoinCommands
	_, _ = fmt.Fprintf(out, "Run this on the new server with Docker (single use, expires %s):\n\n%s\n\n", created.ExpiresAt.Format(time.RFC3339), c.Docker)
	if c.Podman != "" {
		_, _ = fmt.Fprintf(out, "With Podman (rootful; first run: sudo systemctl enable --now podman.socket):\n\n%s\n\n", c.Podman)
	}
	_, _ = fmt.Fprintf(out, "Or, with the agent binary installed (it auto-detects Docker or Podman):\n\n%s\n\n", c.Binary)
	printMacOSJoin(out, c.MacOS)
	printInstallAgentScript(out, created, opts)
}

func printMacOSJoin(out io.Writer, command string) {
	if command == "" {
		return
	}
	agent := "levelrail-agent"
	if b, err := brand.LoadEmbedded(); err == nil {
		agent = b.AgentName()
	}
	next := "When it prints enrolled, press Ctrl-C and run: brew services start " + agent
	// Older servers send a command that stays in the foreground.
	if strings.Contains(command, "brew services") {
		next = "Once enrolled it starts the agent at login by itself, so you can close the terminal."
	}
	_, _ = fmt.Fprintf(out, "On a Mac (beta, start Docker Desktop, OrbStack or Lima first):\n\n%s\n\n%s\n\n", command, next)
}

// installAgentScriptURL is where the installer lives: the control plane does not serve it.
const installAgentScriptURL = "https://raw.githubusercontent.com/glincker/levelrail/main/scripts/install-agent.sh"

// installAgentOpts carries the nodes add flags the installer needs again.
type installAgentOpts struct {
	Name string
	Mesh bool
	// Version pins the agent to the control plane's release; empty takes the newest.
	Version string
}

// releaseVersionPattern excludes dev and commit builds, which publish no agent binary.
var releaseVersionPattern = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)(\.?[0-9]+)?)?$`)

// agentVersionTimeout bounds the lookup: a slow server must not hold back an already minted token.
var agentVersionTimeout = 3 * time.Second

// agentReleaseVersion returns the server's release tag, or "" when unknown. A failed read is not an error.
func agentReleaseVersion(client *apiclient.Client) string {
	ctx, cancel := context.WithTimeout(context.Background(), agentVersionTimeout)
	defer cancel()
	updates, err := client.GetUpdates(ctx)
	if err != nil {
		return ""
	}
	v := apiclient.CleanServerVersion(updates.CurrentVersion)
	if !releaseVersionPattern.MatchString(v) {
		return ""
	}
	return "v" + strings.TrimPrefix(v, "v")
}

// printInstallAgentScript prints the two-step installer form. The token goes
// through stdin so it stays out of the installed host's process list.
func printInstallAgentScript(out io.Writer, created apiclient.CreateNodeJoinTokenResponse, opts installAgentOpts) {
	if created.ControlPlaneAddr == "" || created.Token == "" {
		return
	}
	cmd := "sudo sh install-agent.sh --server " + created.ControlPlaneAddr + " --token-stdin"
	if created.CAFingerprint != "" {
		cmd += " --ca-fingerprint " + created.CAFingerprint
	}
	if opts.Name != "" {
		cmd += " --name " + opts.Name
	}
	if opts.Mesh {
		cmd += " --mesh"
	}
	if opts.Version != "" {
		cmd += " --version " + opts.Version
	}
	_, _ = fmt.Fprintf(out, "Or, as a systemd service (the control plane does not serve the script, so download it first; add --mesh to join the WireGuard mesh):\n\ncurl -fsSL %s -o install-agent.sh\nprintf '%%s' '%s' | %s\n\n", installAgentScriptURL, created.Token, cmd)
}
