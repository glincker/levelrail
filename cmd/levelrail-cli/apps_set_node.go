package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/nodemove"
)

// moveNodePollInterval is how often "apps set-node --with-volumes" polls a move. Not a flag: volume moves finish in seconds to minutes.
const moveNodePollInterval = 500 * time.Millisecond

// runAppsSetNode implements "apps set-node <name> <node-id>". With --with-volumes it runs the stop, copy, move, resume flow.
func runAppsSetNode(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runAppsMoveNode(prog, args, stdout, stderr, lookupEnv, moveNodeConfig{
		cmdLabel:  "apps set-node",
		usage:     appsSetNodeUsage,
		requireID: true,
	})
}

// runAppsClearNode moves an app back to the local node, which is an empty node_id.
func runAppsClearNode(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runAppsMoveNode(prog, args, stdout, stderr, lookupEnv, moveNodeConfig{
		cmdLabel:  "apps clear-node",
		usage:     appsClearNodeUsage,
		requireID: false,
	})
}

// moveNodeConfig holds what differs between set-node and clear-node: the destination.
type moveNodeConfig struct {
	cmdLabel  string
	usage     func(string) string
	requireID bool
}

func runAppsMoveNode(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), cfg moveNodeConfig) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cfg.cmdLabel, "print the updated app (or, with --with-volumes, the finished move record) as JSON to stdout and nothing else", stderr)
	var withVolumes bool
	fs.BoolVar(&withVolumes, "with-volumes", false, "archive and restore every named Docker volume onto the destination node too; the app is stopped for the duration, briefly unavailable. Without this flag, only placement changes and the new node gets a fresh, empty volume instead of the old data")
	var dryRun bool
	if cfg.requireID {
		fs.BoolVar(&dryRun, "dry-run", false, "with --with-volumes, print the move preview and change nothing")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, cfg.usage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest := fs.Args()
	wantCount, wantArgs := 1, "an app name"
	if cfg.requireID {
		wantCount, wantArgs = 2, "an app name and a node id"
	}
	if len(rest) != wantCount {
		_, _ = fmt.Fprintf(stderr, "%s: %s requires %s\n\n", prog, cfg.cmdLabel, wantArgs)
		fs.Usage()
		return exitUsage
	}
	name := rest[0]
	nodeID := ""
	if cfg.requireID {
		nodeID = rest[1]
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	if dryRun {
		if !withVolumes {
			_, _ = fmt.Fprintf(stderr, "%s: %s --dry-run requires --with-volumes\n\n", prog, cfg.cmdLabel)
			fs.Usage()
			return exitUsage
		}
		return previewSetNode(ctx, client, name, nodeID, of, jsonOut, stdout, stderr)
	}

	if !withVolumes {
		// Read first for the warning below; a failed read is left to the move itself to report.
		before, beforeErr := client.GetApp(ctx, name)
		updated, err := client.SetAppNode(ctx, name, nodeID)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("set node for app %q: %w", name, err))
		}
		if beforeErr == nil && len(before.Volumes) > 0 && before.NodeID != updated.NodeID {
			printVolumesLeftBehind(stderr, prog, name, before, updated.NodeID)
		}
		return writeResult(stdout, stderr, of, updated, func() {
			dest := updated.NodeID
			if dest == "" {
				dest = "this control plane (local)"
			}
			_, _ = fmt.Fprintf(stdout, "app %q moved to node %q\n", name, dest)
		})
	}

	move, err := client.MoveAppWithVolumes(ctx, name, nodeID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("move app %q with volumes: %w", name, err))
	}
	progress := newMoveProgress(stderr)
	progress.report(move)
	for move.Status == "running" {
		time.Sleep(moveNodePollInterval)
		moveID := move.ID
		move, err = client.GetAppVolumeMove(ctx, name, moveID)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("poll move %q for app %q: %w", moveID, name, err))
		}
		progress.report(move)
	}
	if move.Status != "succeeded" {
		code := reportError(stdout, stderr, jsonOut, fmt.Errorf("move app %q with volumes: %s (see step %q for what actually ran)", name, move.Error, lastMoveStepName(move)))
		printMoveRecovery(stderr, prog, name, nodeID)
		return code
	}
	return writeResult(stdout, stderr, of, move, func() {
		dest := move.ToNodeID
		if dest == "" {
			dest = "this control plane (local)"
		}
		_, _ = fmt.Fprintf(stdout, "app %q moved to node %q, volumes included\n", name, dest)
		printKeptSource(stdout, move)
	})
}

// printVolumesLeftBehind warns that a plain move left the data, with the commands to move back and then take it along.
func printVolumesLeftBehind(w io.Writer, prog, name string, before apiclient.AppResource, to string) {
	command := func(node string) string {
		if node == "" {
			return fmt.Sprintf("%s apps clear-node %s", prog, name)
		}
		return fmt.Sprintf("%s apps set-node %s %s", prog, name, node)
	}
	volumes := make([]string, 0, len(before.Volumes))
	for _, v := range before.Volumes {
		volumes = append(volumes, v.Name)
	}
	_, _ = fmt.Fprintf(w, "warning: volume data was not copied (%s): the new server does not have this data, so app %q starts empty there, "+
		"or with older data if it ran there before; the data stays on the old one\n"+
		"to move back: %s (data written on the new server since the move stays there)\nthen to move it with its data: %s --with-volumes\n",
		strings.Join(volumes, ", "), name, command(before.NodeID), command(to))
}

// previewSetNode is previewMove plus the server's next command for a refusal.
func previewSetNode(ctx context.Context, client *apiclient.Client, name, nodeID string, of outputFlags, jsonOut bool, stdout, stderr io.Writer) int {
	p, err := client.PreviewMove(ctx, "app", name, nodeID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview move of app %q: %w", name, err))
	}
	text := func() {
		printMovePreview(stdout, p)
		if !p.Allowed && p.Remedy != "" {
			_, _ = fmt.Fprintf(stdout, "next: %s\n", p.Remedy)
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, p, text); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !p.Allowed {
		return exitAPIError
	}
	return exitOK
}

// printKeptSource names the volumes a move copied, which all stay on the server it left.
func printKeptSource(out io.Writer, m appVolumeMoveResource) {
	var volumes []string
	for _, s := range m.Steps {
		if v, ok := strings.CutPrefix(s.Name, "move_volume:"); ok {
			volumes = append(volumes, v)
		}
	}
	if note := nodemove.SourceCopyNote(m.FromNodeID, volumes); note != "" && m.Status == "succeeded" {
		_, _ = fmt.Fprintln(out, note)
	}
}

// lastMoveStepName names the last step a move reached, or "none", for error messages that point at where to look.
func lastMoveStepName(move appVolumeMoveResource) string {
	if len(move.Steps) == 0 {
		return "none"
	}
	return move.Steps[len(move.Steps)-1].Name
}

func moveNodeFlagsUsage(dest string) string {
	return fmt.Sprintf(`Flags:
  --with-volumes            archive and restore every named volume onto %s too (app briefly stopped)
  --token string          API token (default: %s env var, then the credentials file)
  --api-url string       control plane base URL (default: %s env var, then %s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, dest, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func appsSetNodeUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps set-node <name> <node-id> [flags]

Moves an app's placement to node-id. With --with-volumes, also archives
and restores every one of the app's named Docker volumes onto that node,
so its data moves too instead of the destination starting with fresh,
empty volumes (Dokploy calls this "transfer a service"; see
docs/multi-node.md's own "Moving an app with its volumes" section for
exactly what does and doesn't survive a partial failure).

With --with-volumes --dry-run, prints what the move would do (method,
downtime, data size, or why it is refused) and changes nothing.

`, prog) + moveNodeFlagsUsage("the destination node")
}

func appsClearNodeUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps clear-node <name> [flags]

Moves an app back to this control plane's own local node. With
--with-volumes, also archives and restores every one of the app's named
Docker volumes onto the local node; see "%[1]s apps set-node -h" for the
full explanation, this is the identical mechanism with an empty
destination.

`, prog) + moveNodeFlagsUsage("the local node")
}
