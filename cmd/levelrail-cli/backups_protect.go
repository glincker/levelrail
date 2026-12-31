package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runBackupsProtect implements "backups protect": fix what recovery readiness reports, or preview it.
func runBackupsProtect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: eea3b3b359b3
	c := newProtectionCmd(prog, "backups protect", backupsProtectUsage(prog), stdout, stderr, lookupEnv)
	var req apiclient.BackupProtectRequest
	var dryRun, runNow bool
	var recipes repeatedFlag
	c.fs.StringVar(&req.TargetID, "target", "", "backup target ID")
	c.fs.StringVar(&req.Schedule, "schedule", "", "cron schedule"+scheduleWordsHelp)
	c.fs.IntVar(&req.Retain, "retain", 0, "number of backups to keep")
	c.fs.IntVar(&req.RetainDays, "retain-days", 0, "maximum backup age in days")
	c.fs.BoolVar(&dryRun, "dry-run", false, "print the plan and change nothing")
	c.fs.BoolVar(&runNow, "run-now", false, "start a backup for each schedule this creates")
	c.fs.Var(&recipes, "recipe", "backup recipe to apply, as APP/VOLUME=FINGERPRINT from --dry-run (repeatable)")
	if _, exit, ok := c.parse(args, 0); !ok {
		return exit
	}
	if runNow && dryRun {
		return usageError(stderr, prog, "--run-now cannot be used with --dry-run")
	}
	for _, v := range recipes {
		rec, err := parseRecipeFlag(v)
		if err != nil {
			return c.fail(err)
		}
		req.Recipes = append(req.Recipes, rec)
	}
	words, werr := scheduleFromWords("schedule", &req.Schedule)
	if werr != nil {
		return c.fail(werr)
	}
	call := c.client.ApplyBackupProtect
	if dryRun {
		call = c.client.PlanBackupProtect
	}
	res, err := call(context.Background(), req)
	if err != nil {
		return c.fail(fmt.Errorf("backup protect: %w", err))
	}
	words.print(stderr, "")
	var out any = res
	var runs []backupFirstRun
	if runNow && res.Applied {
		runs = startFirstBackups(context.Background(), c.client, res)
		out = backupProtectRunReport{BackupProtectReport: res, FirstRuns: runs}
	}
	code := c.render(out, func() {
		printBackupProtect(stdout, res)
		printFirstRuns(stdout, runs)
	})
	if code == exitOK && res.Applied && (backupProtectIncomplete(res) || firstRunsFailed(runs)) {
		return exitCheckFailed
	}
	return code
}

// backupProtectIncomplete is true when an item was refused; a held item is waiting, not failed.
func backupProtectIncomplete(res apiclient.BackupProtectReport) bool {
	for _, it := range res.Items {
		if it.Status != "created" && it.Status != "pending_approval" {
			return true
		}
		if it.RecipeStatus != "" && it.RecipeStatus != "created" && it.RecipeStatus != "pending_approval" {
			return true
		}
	}
	return false
}

// backupFirstRun is the outcome of starting one new schedule's first backup.
type backupFirstRun struct {
	Kind     string `json:"kind"`
	AppName  string `json:"app_name,omitempty"`
	Name     string `json:"name"`
	BackupID string `json:"backup_id,omitempty"`
	Error    string `json:"error,omitempty"`
}

type backupProtectRunReport struct {
	apiclient.BackupProtectReport
	FirstRuns []backupFirstRun `json:"first_runs"`
}

// startFirstBackups runs every created schedule once; a refused one never stops the others.
func startFirstBackups(ctx context.Context, client *apiclient.Client, res apiclient.BackupProtectReport) []backupFirstRun {
	runs := []backupFirstRun{}
	if res.Target == nil {
		return runs
	}
	for _, it := range res.Items {
		if it.Action != "schedule" || it.Status != "created" {
			continue
		}
		run := backupFirstRun{Kind: it.Kind, AppName: it.AppName, Name: it.Name}
		var started apiclient.BackupHistoryResource
		var err error
		if it.Kind == "database" {
			started, err = client.TriggerBackup(ctx, it.Name, res.Target.ID)
		} else {
			started, err = client.TriggerVolumeBackup(ctx, it.AppName, it.Name, res.Target.ID)
		}
		if err != nil {
			run.Error = err.Error()
		} else {
			run.BackupID = started.ID
		}
		runs = append(runs, run)
	}
	return runs
}

func firstRunsFailed(runs []backupFirstRun) bool {
	for _, run := range runs {
		if run.Error != "" {
			return true
		}
	}
	return false
}

func printFirstRuns(out io.Writer, runs []backupFirstRun) {
	if len(runs) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "\nfirst backups:")
	for _, run := range runs {
		state := "started " + run.BackupID
		if run.Error != "" {
			state = "failed: " + run.Error
		}
		_, _ = fmt.Fprintf(out, "  %s: %s\n", coverageName(run.Kind, run.AppName, run.Name), state)
	}
}

func printBackupProtect(out io.Writer, res apiclient.BackupProtectReport) {
	if res.Target != nil {
		_, _ = fmt.Fprintf(out, "target %s (%s), schedule %q, keeping %d backups\n", res.Target.Name, res.Target.Location, res.Schedule, res.Retain)
	}
	if len(res.Items) == 0 {
		_, _ = fmt.Fprintln(out, "no schedule or drill to create")
	} else {
		tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "RESOURCE\tACTION\tSTATUS\tDETAIL")
		for _, it := range res.Items {
			detail := it.Reason
			if it.ApprovalID != "" {
				detail += " (approval " + it.ApprovalID + ")"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", coverageName(it.Kind, it.AppName, it.Name), it.Action, it.Status, orDash(detail))
		}
		_ = tw.Flush()
		printProtectRecipes(out, res)
	}
	if len(res.Gaps) > 0 {
		_, _ = fmt.Fprintln(out, "\nnot fixed by this:")
		for _, g := range res.Gaps {
			who := "install"
			if g.Name != "" {
				who = coverageName(g.Kind, g.AppName, g.Name)
			}
			_, _ = fmt.Fprintf(out, "  %s: %s\n", who, g.Text)
		}
	}
	if !res.Applied {
		_, _ = fmt.Fprintln(out, "\nnothing changed. Run without --dry-run to apply.")
	}
}

func backupsProtectUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backups protect [--dry-run] [--run-now] [--target ID] [--schedule CRON] [--retain N] [--retain-days N] [--recipe APP/VOLUME=FINGERPRINT ...] [flags]

Acts on "backups readiness": schedules a backup for resources that have none
and starts a restore drill where no recent restore is proven. Each item is
sent with your own access, so some can be denied or wait for approval while
others succeed. Nothing is rolled back. Gaps it cannot fix are listed.
Apps installed from a template can come with a backup recipe. --dry-run shows
its paths and commands, and it is applied only when you pass its --recipe.

Flags:
  --dry-run             print the plan and change nothing
  --run-now             also start a backup for each schedule this creates
  --target string       backup target ID (default: the auto protect target, or the only one)
  --schedule string     cron schedule (default: the instance default)
  --retain int          backups to keep (default: the instance default)
  --retain-days int     maximum backup age in days (default: the instance default)
  --recipe string       backup recipe to apply, as APP/VOLUME=FINGERPRINT from --dry-run (repeatable)
  --token string        API token (default: %[2]s env var, then the credentials file)
  --api-url string      control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string      named credentials profile to read
  --json                print the result as JSON to stdout, nothing else
  --output string       output format: json, ndjson, yaml, table, wide, text or name
  --query string        JMESPath expression to filter the result before printing
  -h, --help            show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
