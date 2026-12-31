package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
)

const fixFailed = "failed"

// fixAllKinds are the kinds --all may run. Restores, deletes, base image rebuilds and ending
// maintenance need their own id.
var fixAllKinds = []string{
	"deploy", attention.KindBackupOverdue, attention.KindScheduledTaskFailing,
	"doctor", "disk", "node_cert",
}

func countFixAll(items []attention.Item) int {
	// ref: db56a5975dd7
	n := 0
	for _, it := range items {
		if slices.Contains(fixAllKinds, it.Kind) && !it.NoBulk {
			n++
		}
	}
	return n
}

func wantsFixAll(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return a == "--all" || a == "-all" || a == "--all=true" })
}

func runAttentionFixAll(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var f attentionFixFlags
	var all bool
	var approved string
	var failure error
	cmd := apiCmd{
		label: "attention fix",
		usage: attentionUsage,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&all, "all", false, "fix every item that can be fixed")
			fs.BoolVar(&f.dryRun, "dry-run", false, "show the plan and change nothing")
			fs.BoolVar(&f.yes, "yes", false, "run the plan")
			fs.StringVar(&approved, "plan", "", "hash of the shown plan, required to run without a prompt")
			fs.StringVar(&f.target, "target", "", "backup target id or name (default: the only configured target)")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			items, unread, err := attention.CollectReport(ctx, c)
			if err != nil {
				return nil, nil, err
			}
			f.noDelete = true
			execute := f.yes && !f.dryRun
			planning := f
			planning.dryRun = true
			results := make([]actionResult, len(items))
			for i, it := range items {
				results[i] = tryFixOfAll(ctx, c, prog, stderr, it, planning, &failure)
			}
			hash, runnable := planHash(results)
			if execute && runnable > 0 {
				switch {
				case approved == "":
					if err := confirmAction(stdinSource, stderr, fmt.Sprintf("run %d fix(es) shown above", runnable), false, "--plan "+hash); err != nil {
						return nil, nil, err
					}
				case approved != hash:
					return nil, nil, newValidationError("the plan is now %s, not %s, nothing was run: review it and pass --plan %s", hash, approved, hash)
				}
				for i, it := range items {
					if results[i].Status != actionDryRun {
						continue
					}
					run := f
					run.expect = results[i].plan
					results[i] = tryFixOfAll(ctx, c, prog, stderr, it, run, &failure)
				}
			}
			for _, e := range unread {
				failure = e
				results = append(results, actionResult{ID: "source", Status: fixFailed, Detail: "could not be read, its items are missing: " + e.Error()})
			}
			next := ""
			if !execute && runnable > 0 {
				next = prog + " attention fix --all --yes --plan " + hash
				if f.target != "" {
					next += " --target " + attention.ShellArg(f.target)
				}
			}
			return results, func(w io.Writer) { printFixAll(w, results, next, runnable) }, nil
		},
	}
	code := runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
	if code == exitOK && failure != nil {
		return exitCodeForError(failure)
	}
	return code
}

// planHash ties --yes to the items and changes that were shown.
func planHash(results []actionResult) (string, int) {
	var lines []string
	for _, r := range results {
		if r.Status == actionDryRun {
			lines = append(lines, r.ID+"\x00"+r.plan)
		}
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:6]), len(lines)
}

func tryFixOfAll(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags, failure *error) actionResult {
	r, err := fixOneOfAll(ctx, c, prog, stderr, it, f)
	if err != nil {
		*failure = err
		return actionResult{ID: it.ID, Status: fixFailed, Detail: err.Error(), Next: it.Command}
	}
	return r
}

func fixOneOfAll(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (actionResult, error) {
	if !slices.Contains(fixAllKinds, it.Kind) {
		next := it.Command
		if it.Kind == attention.KindRestoreDrillFailed || it.Kind == attention.KindBaseImageRebuild || it.Kind == attention.KindMaintenanceLong {
			next = prog + " attention fix " + attention.ShellArg(it.ID)
		}
		return actionResult{ID: it.ID, Status: actionNone, Detail: "not part of --all: " + it.Action, Next: next}, nil
	}
	data, _, err := attentionFixItem(ctx, c, prog, stderr, it, f)
	if err != nil {
		return actionResult{}, err
	}
	r, ok := data.(actionResult)
	if !ok {
		return actionResult{}, fmt.Errorf("unexpected result for %s", it.ID)
	}
	return r, nil
}

func printFixAll(w io.Writer, results []actionResult, run string, runnable int) {
	if len(results) == 0 {
		_, _ = fmt.Fprintln(w, "Nothing needs attention.")
		return
	}
	for _, r := range results {
		line := r.ID + "  " + r.Status
		if r.Status == actionDryRun {
			line = r.ID + "  would fix"
		} else if r.Detail != "" {
			line += "  " + r.Detail
		}
		_, _ = fmt.Fprintln(w, line)
		if r.Next != "" {
			_, _ = fmt.Fprintf(w, "  next: %s\n", r.Next)
		}
	}
	if run != "" {
		_, _ = fmt.Fprintf(w, "Nothing changed. To fix %d: %s\n", runnable, run)
	}
}
