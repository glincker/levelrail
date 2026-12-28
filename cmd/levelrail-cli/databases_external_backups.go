package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

const externalBackupsUsage = `usage: %[1]s databases external-backups NAME [--json]                                     list backups and the schedule
       %[1]s databases external-backups NAME --run [--target ID] [--json]                 back up now
       %[1]s databases external-backups NAME --schedule CRON --target ID [--timezone Z] [--retain N] [--retain-days N] [--pause]
       %[1]s databases external-backups NAME --unschedule                                 stop scheduled backups (stored backups stay)
       %[1]s databases external-backups NAME --restore-test BACKUP_ID [--json]            restore into a throwaway server
`

// runDatabasesExternalBackups implements "databases external-backups".
func runDatabasesExternalBackups(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 766919687e41
	var f dataFlags
	fs := flag.NewFlagSet(prog+" databases external-backups", flag.ContinueOnError)
	fs.SetOutput(stderr)
	f.register(fs)
	run := fs.Bool("run", false, "back up now")
	unschedule := fs.Bool("unschedule", false, "remove the schedule")
	testID := fs.String("restore-test", "", "backup id to restore into a throwaway server")
	var s apiclient.ExternalBackupSchedule
	fs.StringVar(&s.Schedule, "schedule", "", "cron expression to back up on")
	fs.StringVar(&s.TargetID, "target", "", "backup target id")
	fs.StringVar(&s.Timezone, "timezone", "", "IANA time zone of the schedule, default UTC")
	fs.IntVar(&s.Retain, "retain", 0, "keep this many backups, 0 keeps all")
	fs.IntVar(&s.RetainDays, "retain-days", 0, "keep backups this many days, 0 keeps all")
	fs.BoolVar(&s.Paused, "pause", false, "save the schedule paused")
	pos, code, ok := parseInterspersed(fs, args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		_, _ = fmt.Fprintf(stderr, externalBackupsUsage, prog)
		return exitUsage
	}
	name, ctx := pos[0], context.Background()
	client := apiClientFromFlags(prog, f.apiURL, "", f.profile, lookupEnv)
	fail := func(what string, err error) int {
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("%s %q: %w", what, name, err))
	}
	switch {
	case *run:
		out, err := client.TriggerExternalDatabaseBackup(ctx, name, s.TargetID)
		if err != nil {
			return fail("back up", err)
		}
		return renderExternal(stdout, stderr, f.jsonOut, out, func() {
			_, _ = fmt.Fprintf(stdout, "Backup %s started.\n", out.ID)
		}, false)
	case *testID != "":
		out, err := client.TestExternalDatabaseBackup(ctx, name, *testID)
		if err != nil {
			return fail("restore test", err)
		}
		return renderExternal(stdout, stderr, f.jsonOut, out, func() {
			_, _ = fmt.Fprintf(stdout, "Restore test of %s started. The source database is not written.\n", out.ID)
		}, false)
	case *unschedule:
		if err := client.DeleteExternalDatabaseBackupSchedule(ctx, name); err != nil {
			return fail("remove schedule of", err)
		}
		return renderExternal(stdout, stderr, f.jsonOut, map[string]bool{"scheduled": false}, func() {
			_, _ = fmt.Fprintln(stdout, "Schedule removed. Stored backups stay.")
		}, false)
	case s.Schedule != "":
		if err := client.SetExternalDatabaseBackupSchedule(ctx, name, s); err != nil {
			return fail("schedule backups of", err)
		}
		return renderExternal(stdout, stderr, f.jsonOut, s, func() {
			_, _ = fmt.Fprintf(stdout, "Scheduled: %s\n", safeTerminalText(s.Schedule))
		}, false)
	}
	out, err := client.ListExternalDatabaseBackups(ctx, name)
	if err != nil {
		return fail("list backups of", err)
	}
	return renderExternal(stdout, stderr, f.jsonOut, out, func() { printExternalBackups(stdout, out) }, false)
}

func printExternalBackups(w io.Writer, b apiclient.ExternalBackups) {
	if s := b.Schedule; s != nil {
		_, _ = fmt.Fprintf(w, "schedule: %s target=%s retain=%d retain_days=%d paused=%t\n",
			safeTerminalText(s.Schedule), s.TargetID, s.Retain, s.RetainDays, s.Paused)
	} else {
		_, _ = fmt.Fprintln(w, "schedule: none")
	}
	for _, r := range b.Runs {
		_, _ = fmt.Fprintf(w, "%s  %s  %s  %d bytes  restore-test=%s\n", r.ID, r.StartedAt, r.Status, r.SizeBytes, orDash(r.TestStatus))
		if r.Error != "" {
			_, _ = fmt.Fprintf(w, "    %s\n", safeTerminalText(r.Error))
		}
	}
}
