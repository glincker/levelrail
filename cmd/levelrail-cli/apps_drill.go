package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// appDrillRow is one resource's result in the "apps drill" table.
type appDrillRow struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	BackupID   string `json:"backup_id,omitempty"`
	DrillID    string `json:"drill_id,omitempty"`
	Status     string `json:"status"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	Error      string `json:"error,omitempty"`
}

type appDrillResult struct {
	App    string                  `json:"app"`
	Passed bool                    `json:"passed"`
	Rows   []appDrillRow           `json:"resources"`
	Proof  *apiclient.RestoreProof `json:"proof,omitempty"`
}

// runAppsDrill implements "apps drill <app>": drill the newest backup of every
// volume and database of the app, one after another, and print one table.
func runAppsDrill(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1c86b3a0fe6a
	c := newProtectionCmd(prog, "apps drill", appsDrillUsage(prog), stdout, stderr, lookupEnv)
	var timeout time.Duration
	c.fs.DurationVar(&timeout, "timeout", 30*time.Minute, "how long to wait for each drill")
	rest, exit, ok := c.parse(args, 1)
	if !ok {
		return exit
	}
	ctx := context.Background()
	proof, err := c.client.GetAppRestoreProof(ctx, rest[0])
	if err != nil {
		return c.fail(fmt.Errorf("read restore proof of %q: %w", rest[0], err))
	}
	if proof.LocalOnly {
		// A real API-shaped conflict so --json reports "conflict", not "network".
		return c.fail(&apiError{StatusCode: http.StatusConflict, Code: "drill_not_applicable", Message: "restore drills are not applicable to local targets. " + drillLocalHint(prog)})
	}
	res := appDrillResult{App: rest[0], Passed: true}
	if len(proof.Resources) == 0 {
		return c.fail(fmt.Errorf("app %q has no volume or database to drill", rest[0]))
	}
	for _, r := range proof.Resources {
		if r.State == "not_applicable" {
			continue
		}
		row := drillOneResource(ctx, c.client, r, timeout)
		if row.Status != "passed" {
			res.Passed = false
		}
		res.Rows = append(res.Rows, row)
	}
	if after, err := c.client.GetAppRestoreProof(ctx, rest[0]); err == nil {
		res.Proof = &after
	}
	code := c.render(res, func() { printAppDrill(prog, stdout, res) })
	if code == exitOK && !res.Passed {
		return exitCheckFailed
	}
	return code
}

func drillOneResource(ctx context.Context, client *apiclient.Client, r apiclient.RestoreProofResource, timeout time.Duration) appDrillRow {
	row := appDrillRow{Kind: r.Kind, Name: r.Name, BackupID: r.LatestBackupID}
	if r.LatestBackupID == "" {
		row.Status, row.Error = "failed", "no succeeded backup to drill"
		return row
	}
	id, err := client.StartBackupDrill(ctx, r.LatestBackupID)
	if err != nil {
		row.Status, row.Error = "failed", err.Error()
		return row
	}
	row.DrillID = id
	deadline := time.Now().Add(timeout)
	for {
		d, err := client.GetBackupDrill(ctx, id)
		if err != nil {
			row.Status, row.Error = "failed", err.Error()
			return row
		}
		if d.Status != "running" {
			row.Status, row.DurationMS, row.Error = d.Status, d.DurationMS, d.Error
			return row
		}
		if time.Now().After(deadline) {
			row.Status, row.Error = "failed", "still running after "+timeout.String()
			return row
		}
		time.Sleep(2 * time.Second)
	}
}

func printAppDrill(prog string, out io.Writer, res appDrillResult) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RESOURCE\tBACKUP\tRESULT\tTIME\tDETAIL")
	for _, r := range res.Rows {
		_, _ = fmt.Fprintf(tw, "%s %s\t%s\t%s\t%d ms\t%s\n", r.Kind, r.Name, r.BackupID, r.Status, r.DurationMS, errorCell(r.Error))
	}
	_ = tw.Flush()
	for _, r := range res.Rows {
		if strings.Contains(r.Error, "not applicable to local") {
			_, _ = fmt.Fprintln(out, drillLocalHint(prog))
			break
		}
	}
	if res.Proof != nil {
		_, _ = fmt.Fprintf(out, "restore proof: %s (%d of %d resources)\n", res.Proof.State, res.Proof.Proven, res.Proof.Total)
		if res.Proof.RPOSeconds > 0 {
			_, _ = fmt.Fprintf(out, "newest backup is %s old (RPO)\n", (time.Duration(res.Proof.RPOSeconds) * time.Second).Round(time.Minute))
		}
	}
}

// drillLocalHint is the one-line next step when an app has only local backup targets.
func drillLocalHint(prog string) string {
	return fmt.Sprintf("Next step: add a remote backup target, for example `%s backup-targets create --provider r2 --name offsite --bucket BUCKET --access-key-id ID --secret-access-key KEY --endpoint URL`, then back up to it.", prog)
}

func appsDrillUsage(prog string) string {
	return fmt.Sprintf(`Usage: %[1]s apps drill <app> [flags]

Restore the newest backup of every volume and database of the app into a
scratch copy, check it, and print one table. Exits non-zero when any drill fails.

Flags:
  --timeout DURATION   how long to wait for each drill (default 30m)
  --json               print the result as JSON
`, prog)
}
