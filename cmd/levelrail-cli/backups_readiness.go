package main

import (
	"context"
	"fmt"
	"io"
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
	code := c.render(res, func() { printBackupReadiness(stdout, res) })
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

func printBackupReadiness(out io.Writer, res apiclient.BackupReadinessResponse) {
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
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RESOURCE\tVERDICT\tLOSS WINDOW\tOFF BOX\tLAST VERIFIED\tWHY")
	for _, r := range res.Resources {
		why := make([]string, 0, len(r.Reasons))
		for _, reason := range r.Reasons {
			why = append(why, reason.Text)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", coverageName(r.Kind, r.AppName, r.Name), strings.ReplaceAll(r.Verdict, "_", " "),
			backupLossWindow(r.LossWindowSeconds), r.OffBox, orDash(r.LastVerifiedAt), orDash(strings.Join(why, "; ")))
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
