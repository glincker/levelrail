package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// Mirrors upgradeKindMajor; importing it would link backup and alerting into the CLI.
const upgradeKindMajor = "major"

type dbPatch struct {
	name, to string
}

// securityTarget picks the newest smallest step that fixes something and stays on the major line.
func securityTarget(u apiclient.DBUpgradesResource) (apiclient.DBUpgradeTarget, string) {
	// ref: 3e9352a1fcc5
	if u.Active != nil {
		return apiclient.DBUpgradeTarget{}, "an upgrade is already running"
	}
	if len(u.Blockers) > 0 {
		return apiclient.DBUpgradeTarget{}, "blocked: " + strings.Join(u.Blockers, "; ")
	}
	for _, t := range u.Advice.Targets {
		if t.Security && t.Kind != upgradeKindMajor {
			return t, ""
		}
	}
	return apiclient.DBUpgradeTarget{}, "no security patch on the current major line"
}

// attentionDBPatches applies the security patches behind the database updates item.
func attentionDBPatches(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	list := prog + " databases upgrades"
	var plan []dbPatch
	var failed []string
	for _, name := range strings.Split(it.Params["names"], ",") {
		if name == "" {
			continue
		}
		u, err := c.GetDatabaseUpgrades(ctx, name)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: skipped, could not read upgrades: %v\n", name, err)
			failed = append(failed, name)
			continue
		}
		t, why := securityTarget(u)
		if why != "" {
			_, _ = fmt.Fprintf(stderr, "%s: skipped, %s\n", name, why)
			continue
		}
		revert := "reverts if it fails"
		if !u.Policy.RevertOnFailure {
			revert = "no automatic revert under its policy"
		}
		_, _ = fmt.Fprintf(stderr, "%s: %s to %s (backup first, restarts, %s)\n", name, u.Version, t.Version, revert)
		plan = append(plan, dbPatch{name: name, to: t.Version})
	}
	if len(plan) == 0 {
		if len(failed) > 0 {
			return nil, nil, fmt.Errorf("could not read upgrades for %s", strings.Join(failed, ", "))
		}
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "no database can be patched automatically", Next: list})
	}
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Upgrade the databases above", newValidationError("re-run with --yes to upgrade the databases above")); err != nil {
			return nil, nil, err
		}
	}
	started := 0
	for _, p := range plan {
		run, err := c.UpgradeDatabaseNow(ctx, p.name, p.to, p.name)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: upgrade to %s failed to start: %v\n", p.name, p.to, err)
			failed = append(failed, p.name)
			continue
		}
		started++
		_, _ = fmt.Fprintf(stderr, "%s: upgrade %s started\n", p.name, run.ID)
	}
	if len(failed) > 0 {
		return nil, nil, fmt.Errorf("%d upgrade(s) started, not done for %s: see \"%s\"", started, strings.Join(failed, ", "), list)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: fmt.Sprintf("%d upgrade(s) started", started), Next: list})
}
