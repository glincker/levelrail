package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// Vars so tests do not wait.
var (
	copyRemovePoll    = 2 * time.Second
	copyRemoveTimeout = 5 * time.Minute
)

// attentionRetryUpgrade retries an attempt the server calls retryable. The restore check is never skipped.
func attentionRetryUpgrade(ctx context.Context, c *Client, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: cc9a6bf83c40
	id := it.Params["attempt"]
	if id == "" {
		return noAttentionFix(it, it.Command)
	}
	list, err := c.ListSelfUpgradeAttempts(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list upgrade attempts: %w", err)
	}
	i := slices.IndexFunc(list.Attempts, func(a apiclient.SelfUpgradeAttempt) bool { return a.ID == id })
	if i < 0 || list.Attempts[i].Failure == nil || !list.Attempts[i].Failure.Retryable {
		return noAttentionFix(it, it.Command)
	}
	question := "Upgrade the control plane to " + list.Attempts[i].ToVersion + " again, it restarts"
	return applyOneCall(stderr, it, f, oneCall{
		plan:     "retry the upgrade to " + list.Attempts[i].ToVersion,
		question: question, refusal: question + ": pass --yes",
		status: actionStarted, detail: "upgrade started",
		run: func() error {
			if _, err := c.RetrySelfUpgradeAttempt(ctx, id); err != nil {
				return fmt.Errorf("retry upgrade attempt %q: %w", id, err)
			}
			return nil
		},
	})
}

// attentionRebuildIndexes is "databases collation fix" with its typed confirm.
func attentionRebuildIndexes(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	db := it.Params["database"]
	if db == "" {
		db = it.Subject
	}
	plan, err := c.CheckDatabaseCollation(ctx, db)
	if err != nil {
		return nil, nil, fmt.Errorf("check collation of %q: %w", db, err)
	}
	next := prog + " databases collation check " + attention.ShellArg(db)
	printCollationCheck(stderr, plan)
	if plan.RefusedCode == "nothing_to_do" {
		return noAttentionFix(it, next)
	}
	if !plan.CanRebuild {
		return nil, nil, errors.New(plan.Refused)
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:   fmt.Sprintf("rebuild %d indexes of database %s", plan.Indexes, db),
		status: actionStarted, detail: "rebuild of " + db + " started", next: next,
		run: func() error {
			warning := "Backups and upgrades of " + db + " wait meanwhile. Do not deploy schema changes to it until the rebuild ends."
			if err := typedDatabaseConfirm(f, stderr, db, warning,
				fmt.Sprintf("this needs the database name: run \"%s databases collation fix %s --confirm %s\"",
					prog, attention.ShellArg(db), attention.ShellArg(db))); err != nil {
				return err
			}
			if _, err := c.RebuildDatabaseCollation(ctx, db, apiclient.CollationRebuildRequest{PlanHash: plan.PlanHash, Confirm: db}); err != nil {
				return fmt.Errorf("rebuild indexes of %q: %w", db, err)
			}
			return nil
		},
	})
}

// attentionRecreateCopy removes a broken read copy without force, waits for it to go, then adds one on the same node.
func attentionRecreateCopy(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	db, node := it.Params["database"], it.Params["node"]
	if db == "" {
		db = it.Subject
	}
	if node == "" {
		return noAttentionFix(it, it.Command)
	}
	question := "Delete the read copy of " + db + " on node " + node + " and build a new one"
	return applyOneCall(stderr, it, f, oneCall{
		plan:     "remove the read copy of " + db + " on node " + node + ", then add one there again",
		question: question, refusal: question + ": pass --yes",
		status: actionStarted, detail: "a new copy of " + db + " is being built",
		next: prog + " databases copies list " + attention.ShellArg(db),
		run: func() error {
			if _, err := c.RemoveDatabaseCopy(ctx, db, node, false); err != nil {
				return fmt.Errorf("remove copy of %q on node %q: %w", db, node, err)
			}
			if err := waitCopyGone(ctx, c, db, node); err != nil {
				return err
			}
			if _, err := c.AddDatabaseCopy(ctx, db, apiclient.AddDatabaseCopyRequest{NodeID: node}); err != nil {
				return fmt.Errorf("the old copy of %q is removed, adding a new one on node %q failed: %w", db, node, err)
			}
			return nil
		},
	})
}

func waitCopyGone(ctx context.Context, c *Client, db, node string) error {
	ctx, cancel := context.WithTimeout(ctx, copyRemoveTimeout)
	defer cancel()
	for {
		list, err := c.ListDatabaseCopies(ctx, db)
		if err != nil {
			return fmt.Errorf("list copies of %q: %w", db, err)
		}
		i := slices.IndexFunc(list.Copies, func(x apiclient.DatabaseCopyResource) bool { return x.NodeID == node })
		if i < 0 {
			return nil
		}
		if old := list.Copies[i]; old.State != "removing" && old.State != "removing_forced" {
			return fmt.Errorf("the copy of %q on node %q was not removed: %s %s", db, node, old.State, oneLine(old.Message, 160))
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the copy of %q on node %q is still being removed, add it again later: %w", db, node, ctx.Err())
		case <-time.After(copyRemovePoll):
		}
	}
}

// attentionApplyAdvice previews one finding and applies exactly the previewed value.
func attentionApplyAdvice(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	list, err := c.ListAdvisorFindings(ctx, apiclient.AdvisorFindingQuery{})
	if err != nil {
		return nil, nil, fmt.Errorf("list advisor findings: %w", err)
	}
	id := ""
	for _, finding := range list.Findings {
		if finding.CanApply && strings.HasSuffix(it.ID, ":"+finding.ID) {
			id = finding.ID
		}
	}
	if id == "" {
		return noAttentionFix(it, prog+" advisor findings")
	}
	preview, err := c.ApplyAdvisorFinding(ctx, id, false, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("preview advisor finding %q: %w", id, err)
	}
	if preview.Action == nil {
		return noAttentionFix(it, prog+" advisor findings")
	}
	change := fmt.Sprintf("%s: %s -> %s", preview.Resource, formatAdvisorValue(preview.Action, preview.Action.Current), formatAdvisorValue(preview.Action, preview.Action.Value))
	return applyOneCall(stderr, it, f, oneCall{
		plan:     change,
		question: "Apply " + change, refusal: "applying " + change + " needs a yes: pass --yes",
		status: actionDone, detail: "applied " + change,
		run: func() error {
			if _, err := c.ApplyAdvisorFinding(ctx, id, true, preview.Action.Value); err != nil {
				return fmt.Errorf("apply advisor finding %q: %w", id, err)
			}
			return nil
		},
	})
}
