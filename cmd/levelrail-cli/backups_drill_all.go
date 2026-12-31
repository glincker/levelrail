package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

type drillAllResult struct {
	Passed     bool             `json:"passed"`
	Apps       []appDrillResult `json:"apps"`
	Databases  []appDrillRow    `json:"databases,omitempty"`
	NotDrilled []notDrilledDB   `json:"not_drilled,omitempty"`
}

type notDrilledDB struct {
	Name    string `json:"name"`
	Reason  string `json:"reason"`
	Command string `json:"command"`
}

// runBackupsDrillAll drills every app and standalone database that has data on
// a remote target, one after another, so only one scratch restore runs at a time.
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
	seen := map[string]bool{}
	type proofRead struct {
		proof apiclient.RestoreProof
		err   error
	}
	// Only the first reads run together, drills stay one at a time.
	proofs := parallelMap(apps, func(a apiclient.AppResource) (r proofRead) {
		r.proof, r.err = c.client.GetAppRestoreProof(ctx, a.Name)
		return r
	})
	for i, a := range apps {
		proof, err := proofs[i].proof, proofs[i].err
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
			if r.Kind == "database" {
				seen[r.Name] = true
			}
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
	drilled += drillStandaloneDatabases(ctx, prog, c.client, &all, seen, timeout, stderr)
	if drilled == 0 {
		_, _ = fmt.Fprintln(stderr, "no resource was drilled: nothing has a remote backup to restore from")
		all.Passed = false
	}
	code := c.render(all, func() {
		for _, r := range all.Apps {
			_, _ = fmt.Fprintf(stdout, "%s\n", r.App)
			printAppDrill(prog, stdout, r)
		}
		if len(all.Databases) > 0 {
			_, _ = fmt.Fprintln(stdout, "standalone databases")
			printAppDrill(prog, stdout, appDrillResult{Rows: all.Databases})
		}
		for _, n := range all.NotDrilled {
			_, _ = fmt.Fprintf(stdout, "not drilled: database %s (%s): %s\n", n.Name, n.Reason, n.Command)
		}
	})
	if code == exitOK && !all.Passed {
		return exitCheckFailed
	}
	return code
}

// drillStandaloneDatabases drills the databases no app drill covered and
// returns how many it started.
func drillStandaloneDatabases(ctx context.Context, prog string, client *apiclient.Client, all *drillAllResult, seen map[string]bool, timeout time.Duration, stderr io.Writer) int {
	cov, err := client.BackupCoverage(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "databases: could not read the backup coverage: %v\n", err)
		all.Passed = false
		return 0
	}
	local := map[string]bool{}
	for _, t := range cov.Targets {
		local[t.ID] = t.Provider == "local"
	}
	drilled := 0
	for _, r := range cov.Resources {
		if r.Kind != "database" || r.Scratch || seen[r.Name] {
			continue
		}
		switch {
		case r.LastBackupID == "":
			all.NotDrilled = append(all.NotDrilled, notDrilledDB{r.Name, "no backup yet", fmt.Sprintf("%s backups trigger %s --target ID", prog, r.Name)})
		case local[r.TargetID]:
			all.NotDrilled = append(all.NotDrilled, notDrilledDB{r.Name, "backup is on this server only", fmt.Sprintf("%s backups trigger %s --target REMOTE_ID", prog, r.Name)})
		default:
			drilled++
			row := drillOneResource(ctx, client, apiclient.RestoreProofResource{Kind: r.Kind, Name: r.Name, LatestBackupID: r.LastBackupID}, timeout)
			if row.Status != "passed" {
				all.Passed = false
			}
			all.Databases = append(all.Databases, row)
		}
	}
	return drilled
}
