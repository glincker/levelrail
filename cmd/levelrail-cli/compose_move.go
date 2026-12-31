package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

// runComposeMove previews, starts or reports a whole stack move.
func runComposeMove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4ad0a3085392
	var node string
	var dryRun, cancel bool
	cmd, code, ok := parseComposeCmd(prog, "compose move", "compose move <app> [--node N [--dry-run] | --cancel]   without flags: show the latest move", args, 1, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&node, "node", "", "target node id or name")
		fs.BoolVar(&dryRun, "dry-run", false, "print the plan and change nothing")
		fs.BoolVar(&cancel, "cancel", false, "stop the running move and put the stack back")
	})
	if !ok {
		return code
	}
	ctx, app := context.Background(), cmd.args[0]
	switch {
	case cancel:
		m, err := cmd.client.CancelComposeMove(ctx, app)
		if err != nil {
			return reportError(stdout, stderr, cmd.json, fmt.Errorf("cancel stack move: %w", err))
		}
		return renderOrFail(stdout, stderr, cmd.of, m, func() {
			_, _ = fmt.Fprintf(stdout, "cancelling, follow with: compose move %s\n", app)
		})
	case node == "":
		m, err := cmd.client.GetComposeMove(ctx, app)
		if err != nil {
			return reportError(stdout, stderr, cmd.json, fmt.Errorf("get stack move: %w", err))
		}
		exit := renderOrFail(stdout, stderr, cmd.of, m, func() {
			_, _ = fmt.Fprintf(stdout, "%s %s %s\n", m.Status, m.Phase, m.Detail)
		})
		// A script polling this must see a move that did not arrive.
		if exit == exitOK && (m.Status == "reverted" || m.Status == "failed") {
			return exitAPIError
		}
		return exit
	case dryRun:
		p, err := cmd.client.PreviewComposeMove(ctx, app, node)
		if err != nil {
			return reportError(stdout, stderr, cmd.json, fmt.Errorf("preview stack move: %w", err))
		}
		return renderOrFail(stdout, stderr, cmd.of, p, func() {
			printComposeDatabaseLinks(stdout, p.DatabaseLinks)
			for _, s := range p.Services {
				state := "ok"
				if s.Refusal != "" {
					state = "blocked: " + s.Refusal
				}
				_, _ = fmt.Fprintf(stdout, "%s: %d volume(s), %s\n", s.Resource, len(s.Volumes), state)
			}
		})
	}
	m, err := cmd.client.StartComposeMove(ctx, app, node)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("start stack move: %w", err))
	}
	return renderOrFail(stdout, stderr, cmd.of, m, func() {
		_, _ = fmt.Fprintf(stdout, "moving %s, follow with: compose move %s\n", app, app)
	})
}
