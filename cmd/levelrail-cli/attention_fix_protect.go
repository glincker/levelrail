package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// Feed kinds the server names; internal/attention keeps its own unexported copies.
const (
	kindDomainCertFailed  = "domain_cert_failed"
	kindBackupUnprotected = "backup_unprotected"
	kindRestoreUnproven   = "backup_restore_unproven"
)

// attentionDomainCert asks again for a certificate that was never issued.
func attentionDomainCert(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: 2bd414b0ec7a
	app, domain := it.Params["app"], it.Subject
	if app == "" {
		return noAttentionFix(it, it.Command)
	}
	_, _ = fmt.Fprintf(stderr, "request the certificate of %s (app %s) again\n", domain, app)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Request the certificate again", newValidationError("re-run with --yes to request the certificate again")); err != nil {
			return nil, nil, err
		}
	}
	if _, err := c.RenewDomainCertificate(ctx, app, domain, ""); err != nil {
		return nil, nil, fmt.Errorf("request certificate of %q: %w", domain, err)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: "certificate requested for " + domain,
		Next: prog + " domains diagnose " + attention.ShellArg(domain)})
}

// attentionProtect schedules backups for exactly the resources the plan showed.
func attentionProtect(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	target := f.target
	if target == "" {
		id, err := soleBackupTarget(ctx, c, prog)
		if err != nil {
			return nil, nil, err
		}
		target = id
	}
	req := apiclient.ProtectAllRequest{TargetID: target}
	plan, err := c.ProtectAll(ctx, req)
	if err != nil {
		return nil, nil, fmt.Errorf("plan backups: %w", err)
	}
	if len(plan.Plan) == 0 {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "every resource is already scheduled"})
	}
	for _, p := range plan.Plan {
		_, _ = fmt.Fprintf(stderr, "schedule backups of %s %s to target %s, %q\n", p.Kind, coverageName(p.Kind, p.AppName, p.Name), target, plan.Schedule)
	}
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Schedule the backups above", newValidationError("re-run with --yes to schedule the backups above")); err != nil {
			return nil, nil, err
		}
	}
	req.Apply, req.Only = true, plan.Plan
	res, err := c.ProtectAll(ctx, req)
	if err != nil {
		return nil, nil, fmt.Errorf("protect resources: %w", err)
	}
	next := prog + " backups coverage --unprotected"
	if len(res.Failed) > 0 {
		var failed []string
		for _, x := range res.Failed {
			failed = append(failed, coverageName(x.Kind, x.AppName, x.Name)+" ("+x.Error+")")
		}
		return nil, nil, fmt.Errorf("%d resource(s) protected, not done for %s", len(res.Done), strings.Join(failed, ", "))
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionDone, Detail: fmt.Sprintf("%d resource(s) protected", len(res.Done)), Next: next})
}

type drillPlan struct{ name, backupID string }

type restoreTestResource struct{ app, name, kind, state, backupID string }

// restoreTestResources lists each app's volumes and attached database, ordered by app, volumes first.
func restoreTestResources(rows []apiclient.CoverageRowResource) ([]restoreTestResource, error) {
	var out []restoreTestResource
	for _, r := range rows {
		if r.ProofState == "" {
			return nil, fmt.Errorf("the server does not report restore proof, upgrade it and try again")
		}
		apps := r.ProofApps
		if r.Kind != "database" {
			apps = []string{r.AppName}
		}
		for _, app := range apps {
			out = append(out, restoreTestResource{app: app, name: r.Name, kind: r.Kind, state: r.ProofState, backupID: r.LastBackupID})
		}
	}
	slices.SortFunc(out, func(a, b restoreTestResource) int {
		// "volume" sorts ahead of "database".
		return cmp.Or(cmp.Compare(a.app, b.app), cmp.Compare(b.kind, a.kind), cmp.Compare(a.name, b.name))
	})
	return out, nil
}

// attentionRestoreTests starts a restore drill for every app resource without a recent passed one.
func attentionRestoreTests(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	cov, err := c.BackupCoverage(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read backup coverage: %w", err)
	}
	resources, err := restoreTestResources(cov.Resources)
	if err != nil {
		return nil, nil, err
	}
	drills, err := c.ListBackupDrills(ctx, "", "", "", 0)
	if err != nil {
		return nil, nil, fmt.Errorf("list restore drills: %w", err)
	}
	seen := map[string]bool{}
	for _, d := range drills {
		if d.Status == "running" {
			seen[d.BackupID] = true
		}
	}
	var plan []drillPlan
	for _, r := range resources {
		name := r.app + "/" + r.name
		switch {
		case r.state == "not_applicable":
			_, _ = fmt.Fprintf(stderr, "%s: skipped, its backups stay on this server\n", name)
		case r.state != "proven" && r.backupID != "" && !seen[r.backupID]:
			// A database shared by apps is drilled once.
			seen[r.backupID] = true
			plan = append(plan, drillPlan{name: name, backupID: r.backupID})
			_, _ = fmt.Fprintf(stderr, "%s: restore test of backup %s\n", name, r.backupID)
		}
	}
	next := prog + " backups coverage"
	if len(plan) == 0 {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "no restore test to start", Next: next})
	}
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Start the restore tests above", newValidationError("re-run with --yes to start the restore tests above")); err != nil {
			return nil, nil, err
		}
	}
	started := 0
	var failed []string
	for _, p := range plan {
		if _, err := c.StartBackupDrill(ctx, p.backupID); err != nil {
			failed = append(failed, p.name+" ("+err.Error()+")")
			continue
		}
		started++
	}
	if len(failed) > 0 {
		return nil, nil, fmt.Errorf("%d restore test(s) started, not done for %s", started, strings.Join(failed, ", "))
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: fmt.Sprintf("%d restore test(s) started", started), Next: next})
}
