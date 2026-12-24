package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runUpdatesPending implements "updates pending": the read only update center.
func runUpdatesPending(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: f6fa67867f5e
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "updates pending", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s updates pending\n\nLists every pending update your token can read, with versions, risk, backup, how to undo it\nand the command that applies or previews it. Nothing is applied here: see updates apply.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	res, err := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv).GetUpdateCenter(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list pending updates: %w", err))
	}
	return renderUpgradeResult(stdout, stderr, of, res, func() {
		bulk := 0
		defer func() {
			if bulk > 0 {
				_, _ = fmt.Fprintf(stdout, "%d low risk: %s updates apply --low-risk\n", bulk, prog)
			}
		}()
		for _, c := range res.Classes {
			checked := ""
			if c.CheckedAt != nil {
				checked = " checked_at=" + c.CheckedAt.UTC().Format(time.RFC3339)
			}
			_, _ = fmt.Fprintf(stdout, "%s: %s (%d pending, %d unknown)%s %s\n", c.Class, c.Status, c.Pending, c.Unknown, checked, c.Note)
			for _, it := range c.Items {
				if it.Bulk {
					bulk++
				}
				_, _ = fmt.Fprintf(stdout, "  %s %s -> %s risk=%s backup=%s undo=%s (%s) %s\n", it.Name, it.Current, it.Target, it.Risk, backupText(it.Backup), it.Undo.Kind, it.Undo.Note, it.Link)
				if cmd := updateApplyCommand(prog, c.Class, it); cmd != "" {
					_, _ = fmt.Fprintf(stdout, "    %s\n", cmd)
				}
			}
		}
	})
}

func backupText(b apiclient.UpdateCenterBackup) string {
	if b.At != nil {
		return b.State + "@" + b.At.UTC().Format(time.RFC3339)
	}
	return b.State
}

// updateApplyCommand names the next command for an item: an apply where one is safe to run, else the preview.
func updateApplyCommand(prog, class string, it apiclient.UpdateCenterItem) string {
	if it.CanApply && (class == "databases" || class == "agents") {
		return "apply: " + prog + " updates apply " + class + "/" + it.ID
	}
	switch class {
	case "platform":
		return "preview: " + prog + " upgrade"
	case "agents":
		return "preview: " + prog + " nodes agent-update " + it.ID
	case "os":
		return "preview: " + prog + " nodes patch preview " + it.ID
	case "databases":
		return "preview: " + prog + " databases upgrades " + it.ID
	case "images":
		return "apply: " + prog + " apps auto-update check " + it.ID + " --apply"
	case "templates":
		if it.Risk == "low" {
			return "apply: " + prog + " apps template-upgrade bulk --app " + it.ID + " (dry run, prints the confirm command)"
		}
		return "preview: " + prog + " apps template-upgrade bulk --app " + it.ID
	}
	return ""
}
