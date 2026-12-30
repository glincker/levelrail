package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

const externalBackupsUsage = `usage: %[1]s databases external-backups NAME [--json]                                     list backups and the schedule
       %[1]s databases external-backups NAME --run [--target ID] [--wait] [--json]        back up now
       %[1]s databases external-backups NAME --schedule CRON --target ID [--timezone Z] [--retain N] [--retain-days N] [--pause]
       %[1]s databases external-backups NAME --unschedule                                 stop scheduled backups (stored backups stay)
       %[1]s databases external-backups NAME --restore-test BACKUP_ID [--wait] [--json]   restore into a throwaway server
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
	fs.StringVar(&s.Schedule, "schedule", "", "cron expression to back up on"+scheduleWordsHelp)
	fs.StringVar(&s.TargetID, "target", "", "backup target id")
	fs.StringVar(&s.Timezone, "timezone", "", "IANA time zone of the schedule, default UTC")
	fs.IntVar(&s.Retain, "retain", 0, "keep this many backups, 0 keeps all")
	fs.IntVar(&s.RetainDays, "retain-days", 0, "keep backups this many days, 0 keeps all")
	fs.BoolVar(&s.Paused, "pause", false, "save the schedule paused")
	waitP, timeoutP := opWaitFlags(fs, "backup or restore test")
	pos, code, ok := parseInterspersed(fs, args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		_, _ = fmt.Fprintf(stderr, externalBackupsUsage, prog)
		return exitUsage
	}
	words, werr := scheduleFromWords("schedule", &s.Schedule)
	if werr != nil {
		return reportError(stdout, stderr, f.jsonOut, werr)
	}
	waitTimeout, terr := opWaitLimit(waitP, timeoutP)
	if terr != nil {
		return reportError(stdout, stderr, f.jsonOut, terr)
	}
	if *waitP && !*run && *testID == "" {
		return reportError(stdout, stderr, f.jsonOut, newValidationError("--wait needs --run or --restore-test"))
	}
	name, ctx := pos[0], context.Background()
	client := apiClientFromFlags(prog, f.apiURL, "", f.profile, lookupEnv)
	fail := func(what string, err error) int {
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("%s %q: %w", what, name, err))
	}
	check := prog + " databases external-backups " + name
	of := outputFlags{Format: outputTable}
	if f.jsonOut {
		of.Format = outputJSON
	}
	switch {
	case *run:
		out, err := client.TriggerExternalDatabaseBackup(ctx, name, s.TargetID)
		if err != nil {
			return fail("back up", err)
		}
		if *waitP {
			return finishWait(stdout, stderr, f.jsonOut, of, waitTimeout, out, externalRunView(client, name, check, "backup", out,
				func(r apiclient.ExternalBackupRun) (string, string) { return r.Status, r.Error }, nil))
		}
		return renderExternal(stdout, stderr, f.jsonOut, out, func() {
			_, _ = fmt.Fprintf(stdout, "Backup %s started. Check it with: %s\n", out.ID, check)
		}, false)
	case *testID != "":
		// An earlier test result stays on the run until the new test records itself.
		previous := ""
		if *waitP {
			list, err := client.ListExternalDatabaseBackups(ctx, name)
			if err != nil {
				return fail("list backups of", err)
			}
			for _, r := range list.Runs {
				if r.ID == *testID {
					previous = r.TestedAt
				}
			}
		}
		out, err := client.TestExternalDatabaseBackup(ctx, name, *testID)
		if err != nil {
			return fail("restore test", err)
		}
		if *waitP {
			out.TestStatus, out.TestDetail = "running", ""
			return finishWait(stdout, stderr, f.jsonOut, of, waitTimeout, out, externalRunView(client, name, check, "restore test", out,
				func(r apiclient.ExternalBackupRun) (string, string) { return r.TestStatus, r.TestDetail },
				func(r apiclient.ExternalBackupRun) bool { return r.TestStatus == "running" || r.TestedAt != previous }))
		}
		return renderExternal(stdout, stderr, f.jsonOut, out, func() {
			_, _ = fmt.Fprintf(stdout, "Restore test of %s started. The source database is not written. Check it with: %s\n", out.ID, check)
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
		words.print(stderr, s.Timezone)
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

// externalRunView reads one run from the backup list; current, when set, rejects a stale row.
func externalRunView(client *Client, name, resume, label string, started apiclient.ExternalBackupRun, read func(apiclient.ExternalBackupRun) (status, detail string), current func(apiclient.ExternalBackupRun) bool) waitView[apiclient.ExternalBackupRun] {
	return waitView[apiclient.ExternalBackupRun]{
		label: label, id: started.ID, resume: resume,
		status: func(r apiclient.ExternalBackupRun) string { s, _ := read(r); return s },
		detail: func(r apiclient.ExternalBackupRun) string { _, d := read(r); return safeTerminalText(d) },
		fetch: func(ctx context.Context) (apiclient.ExternalBackupRun, bool, error) {
			list, err := client.ListExternalDatabaseBackups(ctx, name)
			if err != nil {
				return started, false, err
			}
			for _, r := range list.Runs {
				if r.ID == started.ID && (current == nil || current(r)) {
					return r, true, nil
				}
			}
			return started, false, nil
		},
	}
}
