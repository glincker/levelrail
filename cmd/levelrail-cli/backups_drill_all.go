package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

type drillAllResult struct {
	Passed bool             `json:"passed"`
	Apps   []appDrillResult `json:"apps"`
}

// runBackupsDrillAll drills every app that has data on a remote target, one app
// after another, so only one scratch restore runs at a time.
func runBackupsDrillAll(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: e5471d31a61b
	c := newProtectionCmd(prog, "backups drill --all", backupsDrillUsage(prog), stdout, stderr, lookupEnv)
	var timeout time.Duration
	c.fs.DurationVar(&timeout, "timeout", 30*time.Minute, "how long to wait for each drill")
	if _, exit, ok := c.parse(args, 0); !ok {
		return exit
	}
	ctx := context.Background()
	apps, err := c.client.ListApps(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("list apps: %w", err))
	}
	all := drillAllResult{Passed: true}
	drilled := 0
	for _, a := range apps {
		proof, err := c.client.GetAppRestoreProof(ctx, a.Name)
		if err != nil {
			// An unreadable proof is not a pass: the app may hold the stale backup.
			_, _ = fmt.Fprintf(stderr, "%s: could not read the restore proof: %v\n", a.Name, err)
			all.Passed = false
			continue
		}
		if proof.LocalOnly || len(proof.Resources) == 0 {
			continue
		}
		res := appDrillResult{App: a.Name, Passed: true}
		for _, r := range proof.Resources {
			if r.State == "not_applicable" {
				continue
			}
			drilled++
			row := drillOneResource(ctx, c.client, r, timeout)
			if row.Status != "passed" {
				res.Passed, all.Passed = false, false
			}
			res.Rows = append(res.Rows, row)
		}
		if after, err := c.client.GetAppRestoreProof(ctx, a.Name); err == nil {
			res.Proof = &after
		}
		all.Apps = append(all.Apps, res)
	}
	if drilled == 0 {
		_, _ = fmt.Fprintln(stderr, "no resource was drilled: nothing has a remote backup to restore from")
		all.Passed = false
	}
	code := c.render(all, func() {
		for _, r := range all.Apps {
			_, _ = fmt.Fprintf(stdout, "%s\n", r.App)
			printAppDrill(prog, stdout, r)
		}
	})
	if code == exitOK && !all.Passed {
		return exitCheckFailed
	}
	return code
}
