package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

// runAppVolumeBackupsSchedule dispatches show/set/clear for an app volume's backup schedule.
func runAppVolumeBackupsSchedule(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appVolumeBackupsScheduleUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appVolumeBackupsScheduleUsage(prog))
		return exitOK
	case "show":
		return runAppVolumeBackupsScheduleShow(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runAppVolumeBackupsScheduleSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "clear":
		return runAppVolumeBackupsScheduleClear(prog, args[1:], stdout, stderr, lookupEnv)
	case "pause":
		return runAppVolumeBackupsSchedulePause(prog, args[1:], true, stdout, stderr, lookupEnv)
	case "resume":
		return runAppVolumeBackupsSchedulePause(prog, args[1:], false, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown app-volume-backups schedule subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appVolumeBackupsScheduleUsage(prog))
		return exitUsage
	}
}

func appVolumeBackupsScheduleUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s app-volume-backups schedule set <app> <volume> [--target ID] --cron EXPR [flags]   configure a recurring backup
  %[1]s app-volume-backups schedule show <app> <volume> [flags]                         show the schedule, last copy and last error
  %[1]s app-volume-backups schedule pause|resume <app> <volume> [flags]
  %[1]s app-volume-backups schedule clear <app> <volume> [flags]                        remove a recurring backup

Run "%[1]s app-volume-backups schedule <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppVolumeBackupsScheduleSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "app-volume-backups schedule set", "print the saved schedule as JSON to stdout and nothing else", stderr)
	var targetID, cron, sqlitePath, zone string
	var retain, retainDays int
	var continuous bool
	fs.StringVar(&zone, "timezone", "", `IANA time zone the cron is read in, e.g. Europe/Berlin (default UTC; omit to keep the saved one, "" for UTC)`)
	fs.BoolVar(&continuous, "continuous", false, "also copy the SQLite database when it changed, so a restore loses up to N minutes of writes (needs --sqlite-path; --continuous=false turns it off)")
	fs.StringVar(&targetID, "target", "", "backup target id to back up to (default: the only target)")
	fs.StringVar(&cron, "cron", "", "standard 5-field cron expression: minute hour day-of-month month day-of-week (required)"+scheduleWordsHelp)
	fs.IntVar(&retain, "retain", 0, "number of backups to keep (0: the server default, backups.schedule_retain_default)")
	fs.IntVar(&retainDays, "retain-days", 0, "delete backups older than this many days (0: no limit), independent of --retain")
	fs.StringVar(&sqlitePath, "sqlite-path", "", "path within the volume to a SQLite .db file: backs it up via sqlite3 .backup instead of a raw volume archive")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s app-volume-backups schedule set <app> <volume> [--target ID] --cron EXPR [flags]\n\nConfigures a recurring backup, replacing any previously configured\nschedule for <app>/<volume>.\n\nFlags:\n", prog))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, ok := requireArgs(fs, stderr, prog, "app-volume-backups schedule set", "an app name and a volume name", 2)
	if !ok {
		return exitUsage
	}
	name, volume := rest[0], rest[1]

	if targetID == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--target is required"))
	}
	if cron == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--cron is required"))
	}

	words, werr := scheduleFromWords("cron", &cron)
	if werr != nil {
		return reportError(stdout, stderr, jsonOut, werr)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	var continuousFlag *bool
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "continuous" {
			continuousFlag = &continuous
		}
	})

	// The PUT replaces the schedule, so keep the settings the caller did not pass.
	if !flagWasSet(fs, "retain") || !flagWasSet(fs, "retain-days") || !flagWasSet(fs, "sqlite-path") {
		stored, gerr := client.GetVolumeBackupSchedule(context.Background(), name, volume)
		if gerr != nil && !isAPINotFound(gerr) {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read backup schedule for %s/%s: %w", name, volume, gerr))
		}
		if !flagWasSet(fs, "retain") {
			retain = stored.Retain
		}
		if !flagWasSet(fs, "retain-days") {
			retainDays = stored.RetainDays
		}
		if !flagWasSet(fs, "sqlite-path") {
			sqlitePath = stored.SqlitePath
		}
	}

	var zoneFlag *string
	if flagWasSet(fs, "timezone") {
		zoneFlag = &zone
	}

	schedule, err := client.SetVolumeBackupSchedule(context.Background(), name, volume, setVolumeBackupScheduleRequest{
		Timezone:   zoneFlag,
		Continuous: continuousFlag,
		TargetID:   targetID,
		Schedule:   cron,
		Retain:     retain,
		RetainDays: retainDays,
		SqlitePath: sqlitePath,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set backup schedule for %s/%s: %w", name, volume, err))
	}

	words.print(stderr, schedule.Timezone)
	return writeResult(stdout, stderr, of, schedule, func() {
		suffix := ""
		if schedule.SqlitePath != "" {
			suffix = fmt.Sprintf(", sqlite path %q", schedule.SqlitePath)
		}
		if schedule.Continuous {
			suffix += fmt.Sprintf(", short-interval copies on: a restore loses up to %d minutes of writes", (schedule.ContinuousIntervalSeconds+59)/60)
		}
		_, _ = fmt.Fprintf(stdout, "backup schedule %q (%s) set for %s/%s (target %s, retain %d, retain_days %d%s)\n", schedule.Schedule, scheduleZoneLabel(schedule.Timezone), name, volume, schedule.TargetID, schedule.Retain, schedule.RetainDays, suffix)
	})
}

func runAppVolumeBackupsScheduleClear(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "app-volume-backups schedule clear", "print {\"cleared\": true} as JSON to stdout on success and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s app-volume-backups schedule clear <app> <volume> [flags]\n\nRemoves <app>/<volume>'s recurring backup schedule. Past backup history is\nunaffected.\n\nFlags:\n", prog))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, ok := requireArgs(fs, stderr, prog, "app-volume-backups schedule clear", "an app name and a volume name", 2)
	if !ok {
		return exitUsage
	}
	name, volume := rest[0], rest[1]

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if err := client.ClearVolumeBackupSchedule(context.Background(), name, volume); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("clear backup schedule for %s/%s: %w", name, volume, err))
	}

	return writeResult(stdout, stderr, of, map[string]bool{"cleared": true}, func() { _, _ = fmt.Fprintf(stdout, "backup schedule removed for %s/%s\n", name, volume) })
}

func runAppVolumeBackupsSchedulePause(prog string, args []string, paused bool, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	verb := pauseVerbName(paused)
	cmd := "app-volume-backups schedule " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cmd, "print the schedule as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s %s <app> <volume> [flags]\n\nThe saved cron, target and retention are kept; manual backups still work.\n\nFlags:\n", prog, cmd))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, cmd, "an app name and a volume name", 2)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.PauseVolumeBackupSchedule(context.Background(), rest[0], rest[1], paused)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s backup schedule for %s/%s: %w", verb, rest[0], rest[1], err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "backup schedule for %s/%s: %sd\n", rest[0], rest[1], verb)
	})
}

func runAppVolumeBackupsScheduleShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmd := "app-volume-backups schedule show"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cmd, "print the schedule as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s %s <app> <volume> [flags]\n\nFlags:\n", prog, cmd))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, cmd, "an app name and a volume name", 2)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetVolumeBackupSchedule(context.Background(), rest[0], rest[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read backup schedule for %s/%s: %w", rest[0], rest[1], err))
	}
	return writeResult(stdout, stderr, of, res, func() { printVolumeBackupSchedule(stdout, res) })
}

func printVolumeBackupSchedule(w io.Writer, s volumeBackupScheduleResource) {
	state := "active"
	if s.Paused {
		state = "paused"
	}
	_, _ = fmt.Fprintf(w, "%s/%s: %q (%s) %s, target %s, retain %d, retain_days %d\n", s.ServiceName, s.VolumeName, s.Schedule, scheduleZoneLabel(s.Timezone), state, orDash(s.TargetID), s.Retain, s.RetainDays)
	if s.Continuous {
		_, _ = fmt.Fprintf(w, "short-interval copies every %ds, last copy: %s\n", s.ContinuousIntervalSeconds, orDash(s.ContinuousLastCopyAt))
	}
	if s.ContinuousLastError != "" {
		_, _ = fmt.Fprintf(w, "last copy error: %s\n", s.ContinuousLastError)
	}
}
