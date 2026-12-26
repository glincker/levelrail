package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesPatchBatch dispatches "nodes patch batch start|status|stop", also spelled "nodes patch-batch".
func runNodesPatchBatch(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 537e61afd7e0
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		_, _ = fmt.Fprint(stdout, nodesPatchUsage(prog))
		return exitOK
	}
	if len(args) == 0 || (args[0] != "start" && args[0] != "status" && args[0] != "stop") {
		_, _ = fmt.Fprint(stderr, nodesPatchUsage(prog))
		return exitUsage
	}
	verb := args[0]
	label := "nodes patch batch " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesPatchUsage(prog)) }
	yes := fs.Bool("yes", false, "start the update; without it only the previews are shown")
	noWait := fs.Bool("no-wait", false, "return once the update starts instead of waiting for it to finish")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	ids := fs.Args()
	if (verb == "start") != (len(ids) > 0) {
		_, _ = fmt.Fprint(stderr, nodesPatchUsage(prog))
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	render := func(b *apiclient.NodePatchBatch) int {
		return renderPatchResult(stdout, stderr, of, b, func() { _, _ = fmt.Fprint(stdout, formatPatchBatch(b)) })
	}

	switch verb {
	case "status":
		b, err := client.GetNodePatchBatch(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get multi server update: %w", err))
		}
		return render(b)
	case "stop":
		b, err := client.StopNodePatchBatch(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("stop multi server update: %w", err))
		}
		return render(b)
	}

	var targets []apiclient.NodePatchBatchTarget
	var previews []apiclient.NodePatchPreview
	for _, id := range ids {
		p, err := client.PreviewNodePatch(ctx, id, false, true)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview patches for node %q: %w", id, err))
		}
		previews = append(previews, p)
		if len(p.Packages) > 0 {
			targets = append(targets, apiclient.NodePatchBatchTarget{NodeID: id, PreviewID: p.PreviewID})
		}
	}
	if !*yes {
		if !jsonOut {
			_, _ = fmt.Fprintln(stderr, "not started: repeat with --yes to install the packages below")
		}
		return renderPatchResult(stdout, stderr, of, previews, func() {
			for _, p := range previews {
				_, _ = fmt.Fprint(stdout, formatPatchPreview(p))
			}
		})
	}
	if len(targets) == 0 {
		_, _ = fmt.Fprintln(stderr, "nothing to update on the listed servers")
		return exitOK
	}
	b, err := client.StartNodePatchBatch(ctx, targets)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start multi server update: %w", err))
	}
	for !*noWait && b != nil && b.Status == "running" {
		time.Sleep(patchWaitPoll)
		// A lost poll means the outcome is unknown: updating the main server restarts the control plane.
		if b, err = client.GetNodePatchBatch(ctx); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("follow multi server update, check it with %s nodes patch batch status: %w", prog, err))
		}
	}
	if code := render(b); code != exitOK {
		return code
	}
	if b != nil && (b.Status == "failed" || b.Status == "interrupted") {
		return exitCheckFailed
	}
	return exitOK
}

func formatPatchBatch(b *apiclient.NodePatchBatch) string {
	if b == nil {
		return "no multi server update has run\n"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "update %s  %s  by %s\n", b.ID, b.Status, sanitizeServerText(b.Actor))
	if b.StopRequested && b.Status == "running" {
		fmt.Fprintf(&out, "stop requested: stopping after the current server\n")
	}
	for _, s := range b.Servers {
		status := s.Status
		if s.Phase != "" {
			status += " (" + s.Phase + ")"
		}
		fmt.Fprintf(&out, "  %s  %s  %d packages\n", sanitizeServerText(s.Name), status, s.Packages)
		if len(s.AlreadyDown) > 0 {
			fmt.Fprintf(&out, "    apps already down before the update: %s\n", sanitizeServerText(strings.Join(s.AlreadyDown, ", ")))
		}
		if s.Error != "" {
			fmt.Fprintf(&out, "    error: %s\n", sanitizeServerText(s.Error))
		}
		if s.RebootRequired {
			fmt.Fprintf(&out, "    a reboot is required\n")
		}
	}
	if b.Error != "" {
		fmt.Fprintf(&out, "error: %s\n", sanitizeServerText(b.Error))
	}
	return out.String()
}
