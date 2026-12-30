package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runBackupsReadiness implements "backups readiness": GET /api/v1/backups/readiness.
func runBackupsReadiness(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 8f3082546d06
	c := newProtectionCmd(prog, "backups readiness", backupsReadinessUsage(prog), stdout, stderr, lookupEnv)
	var check bool
	c.fs.BoolVar(&check, "check", false, "exit non-zero unless every resource is ready")
	if _, exit, ok := c.parse(args, 0); !ok {
		return exit
	}
	res, err := c.client.BackupReadiness(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("backup readiness: %w", err))
	}
	code := c.render(res, func() {
		// Coverage only completes the NEXT commands, so readiness still prints without it.
		cov, err := c.client.BackupCoverage(context.Background())
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "next steps unavailable: %v\n", err)
		}
		printBackupReadiness(stdout, prog, res, cov)
	})
	if code == exitOK && check && res.Verdict != "ready" {
		return exitCheckFailed
	}
	return code
}

func backupLossWindow(seconds *int64) string {
	if seconds == nil {
		return "unknown"
	}
	return humanAge(time.Duration(*seconds) * time.Second)
}

// readinessNext is the one command that moves a resource forward, or "" when none can.
// Keep the order in step with web/src/components/backups/readinessNextStep.ts.
func readinessNext(prog string, r apiclient.ReadinessRow, cov apiclient.BackupCoverageResponse) string {
	var row apiclient.CoverageRowResource
	for _, c := range cov.Resources {
		if c.Kind == r.Kind && c.Name == r.Name && c.AppName == r.AppName {
			row = c
		}
	}
	if row.Name == "" {
		return ""
	}
	has := func(codes ...string) bool {
		for _, reason := range r.Reasons {
			if slices.Contains(codes, reason.Code) {
				return true
			}
		}
		return false
	}
	addTarget := prog + " backup-targets create -h"
	other := ""
	for _, t := range cov.Targets {
		if t.ID != row.TargetID {
			other = t.ID
			break
		}
	}
	scheduleSet := prog + " backups schedule set " + r.Name
	trigger := prog + " backups trigger " + r.Name + " --target "
	if r.Kind == "volume" {
		scheduleSet = prog + " app-volume-backups schedule set " + r.AppName + " " + r.Name
		trigger = prog + " app-volume-backups trigger " + r.AppName + " " + r.Name + " --target "
	}
	drill := prog + " backups drill run --backup " + row.LastBackupID
	switch {
	case len(r.Reasons) == 0:
		return ""
	case len(cov.Targets) == 0:
		return addTarget
	case has("no_schedule") && row.Schedule != "":
		// The target is gone but cron, retention and sqlite path are still saved; a set would replace them all.
		return scheduleSet + " -h"
	case has("no_schedule"):
		return fmt.Sprintf("%s --target %s --cron %q --retain %d", scheduleSet, cov.Targets[0].ID, cov.Defaults.Schedule, cov.Defaults.Retain)
	case has("no_backup", "attempt_failed", "backup_stale", "off_box_stale") && row.TargetID != "":
		return trigger + row.TargetID
	case has("drill_failed") && row.LastBackupID != "":
		return drill
	case has("no_off_box", "off_box_unknown") && other != "":
		return prog + " backups destinations copy set " + other
	case has("drill_unsupported") && other != "":
		// One backup on another target can be drilled and leaves the schedule as it is.
		return trigger + other
	case has("no_off_box", "off_box_unknown", "drill_unsupported"):
		return addTarget
	case has("never_verified", "verify_stale") && row.LastBackupID != "":
		return drill
	}
	return ""
}

func printBackupReadiness(out io.Writer, prog string, res apiclient.BackupReadinessResponse, cov apiclient.BackupCoverageResponse) {
	s := res.Summary
	_, _ = fmt.Fprintf(out, "recovery readiness: %s (%d ready, %d at risk, %d not ready, %d unknown of %d)\n",
		strings.ReplaceAll(res.Verdict, "_", " "), s.Ready, s.AtRisk, s.NotReady, s.Unknown, s.Total)
	if s.WorstLossWindowSeconds != nil {
		_, _ = fmt.Fprintf(out, "worst known loss window if this server died now: %s\n", backupLossWindow(s.WorstLossWindowSeconds))
	}
	if s.WithoutLossWindow > 0 {
		_, _ = fmt.Fprintf(out, "%d resources have no backup known to survive the loss of this server\n", s.WithoutLossWindow)
	}
	if len(res.Resources) == 0 {
		_, _ = fmt.Fprintln(out, "no resources to show")
		return
	}
	_, _ = fmt.Fprintln(out)
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RESOURCE\tVERDICT\tLOSS WINDOW\tOFF BOX\tLAST VERIFIED\tWHY\tNEXT")
	for _, r := range res.Resources {
		why := make([]string, 0, len(r.Reasons))
		for _, reason := range r.Reasons {
			why = append(why, reason.Text)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", coverageName(r.Kind, r.AppName, r.Name), strings.ReplaceAll(r.Verdict, "_", " "),
			backupLossWindow(r.LossWindowSeconds), r.OffBox, orDash(r.LastVerifiedAt), orDash(strings.Join(why, "; ")), orDash(readinessNext(prog, r, cov)))
	}
	_ = tw.Flush()
}

func backupsReadinessUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backups readiness [--check] [flags]

Answers "could you recover today" for every database and app volume: ready,
at risk, not ready or unknown, with the data loss window if this server were
lost and the reasons. Anything unproven is never reported as ready. The
freshness limits are the backups.readiness_* settings.

Flags:
  --check           exit non-zero unless every resource is ready
  --token string    API token (default: %[2]s env var, then the credentials file)
  --api-url string  control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string  named credentials profile to read
  --json            print the result as JSON to stdout, nothing else
  --output string   output format: json, ndjson, yaml, table, wide, text or name
  --query string    JMESPath expression to filter the result before printing
  -h, --help        show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
