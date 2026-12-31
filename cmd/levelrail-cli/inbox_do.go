package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// actionResult is what "inbox do" and "attention fix" print.
type actionResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Next   string `json:"next,omitempty"`
	// plan identifies what a dry run showed, for "attention fix --all --plan".
	plan string
}

const (
	actionDone    = "done"
	actionStarted = "started"
	actionPending = "pending_approval"
	actionDryRun  = "dry_run"
	actionNone    = "no_action"
)

func actionOutput(r actionResult) (any, func(io.Writer), error) {
	// ref: 4015e6946459
	return r, func(w io.Writer) {
		if r.Detail != "" {
			_, _ = fmt.Fprintln(w, r.Detail)
		}
		if r.Next != "" {
			_, _ = fmt.Fprintf(w, "next: %s\n", r.Next)
		}
	}, nil
}

type inboxDoFlags struct {
	approve, reject, stepUp, yes, dryRun bool
	match                                int
	reason                               string
}

func inboxDoCommand(prog string, stderr io.Writer) apiCmd {
	var f inboxDoFlags
	return apiCmd{
		label: "inbox do",
		usage: inboxUsage,
		args:  1,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&f.approve, "approve", false, "approve the request")
			fs.BoolVar(&f.reject, "reject", false, "reject the request")
			fs.IntVar(&f.match, "match", 0, "two digit number the waiting browser shows (sign-in approve)")
			fs.StringVar(&f.reason, "reason", "", "note for a rejected deploy approval")
			fs.BoolVar(&f.stepUp, "step-up", false, stepUpFlagHelp)
			fs.BoolVar(&f.yes, "yes", false, "confirm a retry that replaces the running image (never a protected environment)")
			fs.BoolVar(&f.dryRun, "dry-run", false, "show what would happen and change nothing")
		},
		run: func(ctx context.Context, c *Client, args []string) (any, func(io.Writer), error) {
			id := args[0]
			if f.approve && f.reject {
				return nil, nil, newValidationError("give only one of --approve and --reject")
			}
			kind, ref, _ := strings.Cut(id, ":")
			if (f.approve || f.reject) && kind != "approval" && kind != "signin" {
				return nil, nil, newValidationError("--approve and --reject only apply to approval and sign-in entries")
			}
			switch kind {
			case "deploy":
				return inboxRetry(ctx, c, prog, stderr, id, ref, f)
			case "approval":
				return inboxDeployDecision(ctx, c, prog, stderr, id, ref, f)
			case "signin":
				return inboxSignInDecision(ctx, c, prog, stderr, id, ref, f)
			case attention.KindDBUpgradeFailed:
				return actionOutput(actionResult{ID: id, Status: actionNone, Detail: "a failed upgrade is not retried from the inbox",
					Next: prog + " databases upgrades " + attention.ShellArg(ref)})
			}
			return actionOutput(actionResult{ID: id, Status: actionNone, Detail: "this entry has no action to run",
				Next: prog + " inbox read --id " + attention.ShellArg(id)})
		},
	}
}

func inboxRetry(ctx context.Context, c *Client, prog string, stderr io.Writer, id, deployID string, f inboxDoFlags) (any, func(io.Writer), error) {
	failed, err := c.ListFailedDeploys(ctx, "24h")
	if err != nil {
		return nil, nil, fmt.Errorf("list failed deploys: %w", err)
	}
	for _, d := range failed {
		if d.ID == deployID {
			return retryFailedDeploy(ctx, c, prog, stderr, id, d, f.dryRun, f.yes, "")
		}
	}
	return nil, nil, newValidationError("%s is no longer a current failed deploy, run \"%s inbox list\" again", id, prog)
}

// retryFailedDeploy redeploys the failed image, showing what it replaces first.
func retryFailedDeploy(ctx context.Context, c *Client, prog string, stderr io.Writer, id string, d apiclient.FailedDeployResource, dryRun, yes bool, expect string) (any, func(io.Writer), error) {
	app := attention.ShellArg(d.ServiceName)
	if d.Image == "" {
		return actionOutput(actionResult{ID: id, Status: actionNone, Detail: "the failed deploy built no image, so there is nothing to redeploy",
			Next: prog + " apps diagnose " + app})
	}
	current, err := c.GetApp(ctx, d.ServiceName)
	if err != nil {
		return nil, nil, fmt.Errorf("read app %q: %w", d.ServiceName, err)
	}
	_, _ = fmt.Fprintf(stderr, "retry deploy of %s\n  image now:    %s\n  image to run: %s\n", d.ServiceName, orDash(current.Image), d.Image)
	images := current.Image + " -> " + d.Image
	if dryRun {
		return actionOutput(actionResult{ID: id, Status: actionDryRun, Detail: "nothing changed", plan: images})
	}
	if err := checkPlanned(expect, images); err != nil {
		return nil, nil, err
	}
	if current.Image != d.Image && !yes {
		return nil, nil, newValidationError("this replaces the image of %s with the failed one; re-run with --yes to confirm", d.ServiceName)
	}
	// --yes answers for the image shown above, not for a protected environment the plan cannot name.
	res, err := c.DeployApp(ctx, d.ServiceName, d.Image, false)
	if refused, ok := protectedEnvironmentError(err); ok {
		return nil, nil, newValidationError("%s\nnothing was deployed; to confirm it run: %s apps deploy %s --image %s --confirm",
			refused.Message, prog, app, attention.ShellArg(d.Image))
	}
	if err != nil {
		return nil, nil, fmt.Errorf("retry deploy of %q: %w", d.ServiceName, err)
	}
	if a := res.PendingApproval; a != nil {
		return actionOutput(actionResult{ID: id, Status: actionPending, Detail: "waiting for a second person to approve, nothing deployed yet",
			Next: prog + " deploy-approvals get " + attention.ShellArg(a.ID)})
	}
	next := prog + " apps status " + app
	return actionOutput(actionResult{ID: id, Status: actionStarted, Detail: strings.TrimSpace("deploy started " + res.DeployID), Next: next})
}

func inboxDeployDecision(ctx context.Context, c *Client, prog string, stderr io.Writer, id, approvalID string, f inboxDoFlags) (any, func(io.Writer), error) {
	a, err := c.GetDeployApproval(ctx, approvalID)
	if err != nil {
		return nil, nil, fmt.Errorf("read approval: %w", err)
	}
	now := "unknown"
	if app, aerr := c.GetApp(ctx, a.ServiceName); aerr == nil {
		now = orDash(app.Image)
	}
	_, _ = fmt.Fprintf(stderr, "%s of %s requested by %s (%s)\n  image now:    %s\n  image to run: %s\n", a.Action, a.ServiceName, orDash(a.RequestedByName), a.Status, now, a.Image)
	if removes := approvalRemovesLine(a); removes != "" {
		_, _ = fmt.Fprintf(stderr, "  also removes: %s (data volumes are kept)\n", removes)
	}
	if !f.approve && !f.reject {
		return actionOutput(actionResult{ID: id, Status: actionNone, Detail: "choose a decision",
			Next: prog + " inbox do " + attention.ShellArg(id) + " --approve (or --reject)"})
	}
	if f.dryRun {
		return actionOutput(actionResult{ID: id, Status: actionDryRun, Detail: "nothing changed"})
	}
	if f.reject {
		reject := func(p *apiclient.StepUpProof) (apiclient.DeployApprovalResource, error) {
			return c.RejectDeployApprovalWithProof(ctx, approvalID, f.reason, p)
		}
		if f.stepUp {
			_, err = withStepUp(stderr, reject)
		} else {
			_, err = reject(nil)
		}
		if err != nil {
			return nil, nil, approvalStepUpHint(err)
		}
		return actionOutput(actionResult{ID: id, Status: actionDone, Detail: "rejected, nothing deployed"})
	}
	approve := func(p *apiclient.StepUpProof) (apiclient.DeployApprovalDecisionResult, error) {
		return c.ApproveDeployApprovalWithProof(ctx, approvalID, p)
	}
	var res apiclient.DeployApprovalDecisionResult
	if f.stepUp {
		res, err = withStepUp(stderr, approve)
	} else {
		res, err = approve(nil)
	}
	if err != nil {
		return nil, nil, approvalStepUpHint(err)
	}
	if res.Approval.Status == "pending" {
		return actionOutput(actionResult{ID: id, Status: actionPending,
			Detail: fmt.Sprintf("recorded: %d of %d approvers, nothing deployed yet", res.Approval.ApprovalsReceived, res.Approval.ApprovalsRequired)})
	}
	if a.Action == approvalActionRestoreApp {
		return actionOutput(actionResult{ID: id, Status: actionDone, Detail: "approved: " + restoredNotice(prog, sanitizeServerText(a.ServiceName))})
	}
	if a.Action == approvalActionDeleteApp {
		printRemovalResults(stderr, res.Cleanup)
		detail := "approved, the app is deleted"
		if cleanupExitCode(res.Cleanup) != exitOK {
			detail += ", but a part of its cleanup failed or was not confirmed"
		}
		return actionOutput(actionResult{ID: id, Status: actionDone, Detail: detail})
	}
	return actionOutput(actionResult{ID: id, Status: actionStarted, Detail: "approved, the deploy runs now",
		Next: prog + " apps status " + attention.ShellArg(a.ServiceName)})
}

func inboxSignInDecision(ctx context.Context, c *Client, prog string, stderr io.Writer, id, approvalID string, f inboxDoFlags) (any, func(io.Writer), error) {
	reqs, err := c.ListSignInRequests(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list sign-in requests: %w", err)
	}
	found := false
	for _, a := range reqs.Approvals {
		if a.ID == approvalID {
			found = true
			_, _ = fmt.Fprintf(stderr, "new browser sign-in from %s  %s\n", a.RequesterIP, a.UserAgent)
		}
	}
	if !found {
		return nil, nil, newValidationError("%s is no longer waiting, run \"%s inbox list\" again", id, prog)
	}
	if !f.approve && !f.reject {
		return actionOutput(actionResult{ID: id, Status: actionNone, Detail: "approve only if this sign-in is yours",
			Next: prog + " inbox do " + attention.ShellArg(id) + " --approve --match NN (or --reject)"})
	}
	if f.approve && (f.match < 10 || f.match > 99) {
		return nil, nil, newValidationError("--approve needs --match with the two digit number the waiting browser shows")
	}
	if f.dryRun {
		return actionOutput(actionResult{ID: id, Status: actionDryRun, Detail: "nothing changed"})
	}
	if err := c.DecideLoginApproval(ctx, approvalID, f.approve, f.match); err != nil {
		return nil, nil, err
	}
	done := "sign-in denied"
	if f.approve {
		done = "sign-in approved"
	}
	return actionOutput(actionResult{ID: id, Status: actionDone, Detail: done})
}
