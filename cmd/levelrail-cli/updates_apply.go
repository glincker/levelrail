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
)

// updatesApplyPoll is how often a started run is read; tests shorten it.
var updatesApplyPoll = 3 * time.Second

// updatesApplyReadErrors is how many reads in a row may fail before a started run counts as lost.
const updatesApplyReadErrors = 5

type plannedUpdate struct {
	class string
	item  apiclient.UpdateCenterItem
	// token binds a template apply to what its dry run showed.
	token string
}

type updateOutcome struct {
	ID      string `json:"id"`
	Current string `json:"current,omitempty"`
	Target  string `json:"target,omitempty"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

type updatesApplyResult struct {
	DryRun  bool            `json:"dry_run"`
	Results []updateOutcome `json:"results"`
}

const (
	outcomePlanned = "planned"
	outcomeSkipped = "skipped"
	outcomeDone    = "done"
	outcomeStarted = "started"
	outcomeFailed  = "failed"
	// outcomeUnknown is an update that started, or may have, and whose end was not seen.
	outcomeUnknown      = "unknown"
	outcomeNotAttempted = "not_attempted"
)

func updateEffect(class string) string {
	// ref: 11ff26f97783
	switch class {
	case "databases":
		return "restarts the database"
	case "agents":
		return "restarts the agent, skipping its maintenance window and hold"
	}
	return "redeploys the app"
}

// runUpdatesApply implements "updates apply <class>/<name>" and "updates apply --low-risk".
func runUpdatesApply(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	target := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		target, args = args[0], args[1:]
	}
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "updates apply", "print the result as JSON to stdout and nothing else", stderr)
	lowRisk := fs.Bool("low-risk", false, "apply every update the server marks as low risk, one at a time")
	dryRun := fs.Bool("dry-run", false, "show the plan and change nothing")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	wait := fs.Duration("timeout", 30*time.Minute, "longest wait for one started upgrade to finish")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s updates apply <class>/<name> [flags]\n  %[1]s updates apply --low-risk [--dry-run] [--yes]\n\nShows what changes and what restarts, then applies one at a time. --low-risk never includes major\nversions, end of life or security moves, unknown risk, the control plane or OS packages, and skips\ndatabases with blockers or no recent backup.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if (target == "") == !*lowRisk {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	center, err := client.GetUpdateCenter(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list pending updates: %w", err))
	}
	plan, skipped, err := planUpdates(prog, center, target)
	if err == nil {
		plan, skipped, err = dryRunTemplates(ctx, client, plan, skipped)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if target != "" && len(plan) == 0 {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s was not applied: %s", target, skipped[0].Message))
	}

	// The plan goes to stderr under --json so stdout stays one document.
	planOut := stdout
	if jsonOut {
		planOut = stderr
	}
	for _, p := range plan {
		_, _ = fmt.Fprintf(planOut, "%s/%s  %s -> %s  (%s)\n", p.class, p.item.Name, p.item.Current, updateTargetText(p.item), updateEffect(p.class))
	}
	for _, s := range skipped {
		_, _ = fmt.Fprintf(planOut, "skip %s: %s\n", s.ID, s.Message)
	}
	result := updatesApplyResult{DryRun: *dryRun, Results: []updateOutcome{}}
	if *dryRun || len(plan) == 0 {
		for _, p := range plan {
			result.Results = append(result.Results, outcomeOf(p, outcomePlanned, ""))
		}
		result.Results = append(result.Results, skipped...)
		return renderUpgradeResult(stdout, stderr, of, result, func() {
			if len(plan) == 0 {
				_, _ = fmt.Fprintln(stdout, "nothing to apply")
				return
			}
			_, _ = fmt.Fprintln(stdout, "dry run: nothing was changed")
		})
	}
	if !*yes {
		if err := confirmDestructive(stderr, fmt.Sprintf("Apply %d update(s)?", len(plan))); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	failed, lost := 0, ""
	for _, p := range plan {
		if lost != "" {
			failed++
			msg := "stopped because the end of " + lost + " is unknown"
			result.Results = append(result.Results, outcomeOf(p, outcomeNotAttempted, msg))
			_, _ = fmt.Fprintf(planOut, "%s/%s: %s %s\n", p.class, p.item.Name, outcomeNotAttempted, msg)
			continue
		}
		runCtx, cancel := context.WithTimeout(ctx, *wait)
		status, msg := applyOneUpdate(runCtx, client, p, *lowRisk)
		cancel()
		if status == outcomeUnknown {
			lost = p.class + "/" + p.item.Name
		}
		// A named update that was skipped is not what the caller asked for.
		if status == outcomeFailed || status == outcomeUnknown || (target != "" && status == outcomeSkipped) {
			failed++
		}
		result.Results = append(result.Results, outcomeOf(p, status, msg))
		_, _ = fmt.Fprintf(planOut, "%s/%s: %s %s\n", p.class, p.item.Name, status, msg)
	}
	result.Results = append(result.Results, skipped...)
	code := renderUpgradeResult(stdout, stderr, of, result, func() {})
	if code == exitOK && failed > 0 {
		return reportError(io.Discard, stderr, false, fmt.Errorf("%d of %d update(s) did not complete", failed, len(plan)))
	}
	return code
}

func updateTargetText(it apiclient.UpdateCenterItem) string {
	if it.Target == "" {
		return "newer image"
	}
	return it.Target
}

func outcomeOf(p plannedUpdate, status, msg string) updateOutcome {
	return updateOutcome{ID: p.class + "/" + p.item.ID, Current: p.item.Current, Target: p.item.Target, Status: status, Message: msg}
}

// planUpdates picks the named item, or every bulk item, and says why the rest stay out.
func planUpdates(prog string, center apiclient.UpdateCenter, target string) ([]plannedUpdate, []updateOutcome, error) {
	var plan []plannedUpdate
	var skipped []updateOutcome
	class, name, named := strings.Cut(target, "/")
	if target != "" && !named {
		return nil, nil, errors.New("name the update as <class>/<name>, for example databases/pg")
	}
	for _, c := range center.Classes {
		for _, it := range c.Items {
			p := plannedUpdate{class: c.Class, item: it}
			switch {
			case target == "" && it.Bulk:
				plan = append(plan, p)
			case target == "":
				skipped = append(skipped, outcomeOf(p, outcomeSkipped, it.Skip))
			case c.Class != class || (it.ID != name && it.Name != name):
			case it.CanApply:
				plan = append(plan, p)
			default:
				why := it.Skip
				if why == "" {
					why = "this update cannot be applied from here"
				}
				if cmd := updateApplyCommand(prog, c.Class, it); cmd != "" {
					why += " (" + cmd + ")"
				}
				skipped = append(skipped, outcomeOf(p, outcomeSkipped, why))
			}
		}
	}
	if target != "" && len(plan)+len(skipped) == 0 {
		return nil, nil, fmt.Errorf("no pending update %q; list them with: %s updates pending", target, prog)
	}
	return plan, skipped, nil
}

// dryRunTemplates asks the bulk route for each template's plan and confirm token.
func dryRunTemplates(ctx context.Context, client *Client, plan []plannedUpdate, skipped []updateOutcome) ([]plannedUpdate, []updateOutcome, error) {
	kept := plan[:0]
	dry := true
	for _, p := range plan {
		if p.class != "templates" {
			kept = append(kept, p)
			continue
		}
		res, err := client.BulkTemplateUpgrade(ctx, apiclient.TemplateUpgradeBulkRequest{Apps: []string{p.item.ID}, DryRun: &dry})
		if err != nil {
			return nil, nil, fmt.Errorf("preview %s: %w", p.item.ID, err)
		}
		i := slices.IndexFunc(res.Results, func(r apiclient.TemplateUpgradeBulkResult) bool { return r.AppID == p.item.ID })
		if i < 0 || res.Results[i].Status != outcomePlanned {
			why := "no upgrade is available"
			if i >= 0 {
				why = res.Results[i].Message
			}
			skipped = append(skipped, outcomeOf(p, outcomeSkipped, why))
			continue
		}
		p.token = res.ConfirmToken
		kept = append(kept, p)
	}
	return kept, skipped, nil
}

// stillAsShown rereads the update center, so nothing that moved since the plan was printed is applied.
func stillAsShown(ctx context.Context, client *Client, p plannedUpdate, bulk bool) error {
	center, err := client.GetUpdateCenter(ctx)
	if err != nil {
		return fmt.Errorf("recheck: %w", err)
	}
	for _, c := range center.Classes {
		for _, it := range c.Items {
			if c.Class == p.class && it.ID == p.item.ID {
				if it.Current != p.item.Current || it.Target != p.item.Target || !it.CanApply || (bulk && !it.Bulk) {
					return errors.New("it changed since the plan was shown; run the command again")
				}
				return nil
			}
		}
	}
	return errors.New("it is no longer pending")
}

func applyOneUpdate(ctx context.Context, client *Client, p plannedUpdate, bulk bool) (string, string) {
	if err := stillAsShown(ctx, client, p, bulk); err != nil {
		return outcomeSkipped, err.Error()
	}
	var status, msg string
	var err error
	switch p.class {
	case "databases":
		status, msg, err = applyDatabaseUpdate(ctx, client, p)
	case "templates":
		status, msg, err = applyTemplateUpdate(ctx, client, p)
	case "images":
		var res apiclient.ImageAutoUpdateResource
		res, err = client.CheckImageAutoUpdate(ctx, p.item.ID, true)
		status, msg = imageOutcome(res.LastResult), res.LastResult
	case "agents":
		err = client.NodeAgentUpdateControl(ctx, p.item.ID, "override")
		status, msg = outcomeStarted, "the node updates on its next check"
	default:
		return outcomeSkipped, "this class cannot be applied from here"
	}
	var refused *apiclient.APIError
	switch {
	case errors.As(err, &refused):
		return outcomeFailed, err.Error()
	case err != nil:
		return outcomeUnknown, "no answer from the server, it may have started: " + err.Error()
	}
	return status, msg
}

// imageOutcome reads the check route's result: it answers 200 for a skip and for an image that is up to date too.
func imageOutcome(result string) string {
	if strings.HasPrefix(result, "redeployed") {
		return outcomeDone
	}
	return outcomeSkipped
}

// followRun polls read until it reports an outcome, riding out short read failures.
func followRun(ctx context.Context, read func() (status, msg string, err error)) (string, string) {
	misses := 0
	for {
		status, msg, err := read()
		switch {
		case err != nil:
			if misses++; misses >= updatesApplyReadErrors {
				return outcomeUnknown, "started, but reading its progress failed: " + err.Error()
			}
		case status != "":
			return status, msg
		default:
			misses = 0
		}
		if err := waitPoll(ctx); err != nil {
			return outcomeUnknown, err.Error()
		}
	}
}

func waitPoll(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return errors.New("still running when the wait ended; it continues on the server")
	case <-time.After(updatesApplyPoll):
		return nil
	}
}

// applyDatabaseUpdate starts the upgrade and follows that run, not the database's previous one.
func applyDatabaseUpdate(ctx context.Context, client *Client, p plannedUpdate) (string, string, error) {
	run, err := client.UpgradeDatabaseNow(ctx, p.item.ID, p.item.Target, p.item.ID)
	if err != nil {
		return "", "", err
	}
	status, msg := followRun(ctx, func() (string, string, error) {
		res, err := client.GetDatabaseUpgrades(ctx, p.item.ID)
		if err != nil {
			return "", "", err
		}
		for _, h := range res.History {
			if h.ID != run.ID {
				continue
			}
			switch h.State {
			case "succeeded":
				return outcomeDone, "", nil
			case "failed":
				return outcomeFailed, h.Reason, nil
			case "reverted":
				return outcomeFailed, "reverted: " + h.Reason, nil
			}
		}
		return "", "", nil
	})
	return status, msg, nil
}

func applyTemplateUpdate(ctx context.Context, client *Client, p plannedUpdate) (string, string, error) {
	// A missing previous run is normal, so its error only leaves the zero value.
	prev, _ := client.GetTemplateUpgradeRun(ctx, p.item.ID)
	dry := false
	res, err := client.BulkTemplateUpgrade(ctx, apiclient.TemplateUpgradeBulkRequest{Apps: []string{p.item.ID}, DryRun: &dry, ConfirmToken: p.token})
	if err != nil {
		return "", "", err
	}
	if len(res.Results) != 1 || res.Results[0].Status != outcomeStarted {
		why := "the server did not start it"
		if len(res.Results) > 0 {
			why = res.Results[0].Message
		}
		return outcomeFailed, why, nil
	}
	status, msg := followRun(ctx, func() (string, string, error) {
		run, err := client.GetTemplateUpgradeRun(ctx, p.item.ID)
		if err != nil {
			return "", "", err
		}
		this := run.StartedAt != prev.StartedAt || run.FromRevision != prev.FromRevision
		if this && run.State != "watching" {
			if run.State == "succeeded" {
				return outcomeDone, "", nil
			}
			return outcomeFailed, run.State + ": " + run.Message, nil
		}
		return "", "", nil
	})
	return status, msg, nil
}
