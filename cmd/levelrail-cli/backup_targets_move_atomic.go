package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

type atomicMove struct {
	client         *Client
	from, to       apiclient.BackupTargetResource
	stdout, stderr io.Writer
	jsonOut        bool
	of             outputFlags
	dryRun, yes    bool
	allowPlain     bool
}

// run plans on the server, confirms, then applies that exact plan in one transaction.
func (m atomicMove) run(ctx context.Context) int {
	// ref: 795075e48ea8
	fail := func(err error) int { return reportError(m.stdout, m.stderr, m.jsonOut, err) }
	req := apiclient.MoveBackupTargetRequest{To: m.to.ID, DryRun: true}
	plan, err := m.client.MoveBackupTarget(ctx, m.from.ID, req)
	if err != nil {
		return fail(fmt.Errorf("plan the move, nothing was changed: %w", err))
	}
	render := func(res apiclient.BackupTargetMove) int {
		if err := renderResult(m.stdout, m.of.Format, m.of.Query, res, func() { printAtomicMove(m.stdout, res) }); err != nil {
			_, _ = fmt.Fprintln(m.stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	if m.dryRun {
		if code := render(plan); code != exitOK || plan.ProbeError == "" {
			return code
		}
		return exitCheckFailed
	}
	if plan.ProbeError != "" {
		return fail(newValidationError("test of new target %q failed, nothing was changed: %s", m.to.ID, plan.ProbeError))
	}
	if downgrade := encryptionDowngrades(m.from, m.to); len(downgrade) > 0 && !m.allowPlain {
		return fail(newValidationError("%s Nothing was changed: turn encryption on for %q, or pass --allow-unencrypted", strings.Join(downgrade, " "), m.to.Name))
	}
	if !m.yes {
		printAtomicMove(m.stderr, plan)
	}
	if err := confirmAction(os.Stdin, m.stderr, fmt.Sprintf("Point these schedules at %q", m.to.Name), m.yes, "--yes"); err != nil {
		return fail(err)
	}
	req.DryRun, req.PlanHash = false, plan.PlanHash
	res, err := m.client.MoveBackupTarget(ctx, m.from.ID, req)
	if err != nil {
		return fail(fmt.Errorf("move backup target %q: %w", m.from.ID, err))
	}
	return render(res)
}

func printAtomicMove(w io.Writer, r apiclient.BackupTargetMove) {
	verb := "moved"
	if r.DryRun {
		verb = "would move"
	}
	for _, g := range []struct {
		kind  string
		names []string
	}{{moveKindDatabase, r.Databases}, {moveKindVolume, r.Volumes}, {moveKindCompose, r.Compose}} {
		for _, n := range g.names {
			_, _ = fmt.Fprintf(w, "  %s: %s %s\n", verb, g.kind, n)
		}
	}
	if len(r.Databases)+len(r.Volumes)+len(r.Compose) == 0 {
		_, _ = fmt.Fprintln(w, "no database, volume or compose database schedule uses the old target")
	}
	for _, s := range r.Stays {
		_, _ = fmt.Fprintf(w, "stays on the old target: %s (%d): %s\n", s.Kind, s.Count, strings.Join(s.Names, ", "))
	}
	if r.ProbeError != "" {
		_, _ = fmt.Fprintf(w, "new target test failed: %s\n", r.ProbeError)
	}
}
