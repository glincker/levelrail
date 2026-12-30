package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsProjectsRestoreSchedule implements "projects restore-schedule get|set <project>".
func runAppsProjectsRestoreSchedule(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 20756e7a51c4
	if len(args) == 0 || (args[0] != "get" && args[0] != "set") {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s projects restore-schedule get <project>\n  %[1]s projects restore-schedule set <project> --cron EXPR --keep N [--disable]\n", prog)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "projects restore-schedule "+sub, "print as JSON", stderr)
	var cron string
	var keep int
	var disable bool
	if sub == "set" {
		fs.StringVar(&cron, "cron", "", "5 field cron expression, for example \"0 3 * * *\""+scheduleWordsHelp)
		fs.IntVar(&keep, "keep", 0, "scheduled points to keep")
		fs.BoolVar(&disable, "disable", false, "save the schedule switched off")
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if len(fs.Args()) != 1 {
		return usageError(stderr, prog, fmt.Sprintf("projects restore-schedule %s needs one project argument", sub))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	project := resolveProjectID(client, fs.Args()[0])
	var (
		out apiclient.ProjectRestoreSchedule
		err error
	)
	enabled := !disable
	// The PUT replaces the schedule, so keep the stored values not passed.
	if sub == "set" && anyUnset(fs, "cron", "keep", "disable") {
		cur, gerr := client.GetProjectRestoreSchedule(ctx, project)
		if gerr == nil && cur.Cron != "" {
			if !flagWasSet(fs, "cron") {
				cron = cur.Cron
			}
			if !flagWasSet(fs, "keep") {
				keep = cur.Keep
			}
			if !flagWasSet(fs, "disable") {
				enabled = cur.Enabled
			}
		}
		if gerr != nil && !isAPINotFound(gerr) && cron != "" && keep >= 1 {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read restore schedule: %w", gerr))
		}
	}
	if sub == "set" && (cron == "" || keep < 1) {
		return usageError(stderr, prog, "--cron and --keep are required")
	}
	words, werr := scheduleFromWords("cron", &cron)
	if werr != nil {
		return reportError(stdout, stderr, jsonOut, werr)
	}
	if !flagWasSet(fs, "cron") {
		words = scheduleNote{}
	}
	if sub == "get" {
		out, err = client.GetProjectRestoreSchedule(ctx, project)
	} else {
		out, err = client.PutProjectRestoreSchedule(ctx, project, apiclient.PutProjectRestoreScheduleRequest{Enabled: enabled, Cron: cron, Keep: keep})
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore schedule %s: %w", sub, err))
	}
	words.print(stderr, "")
	return writeResult(stdout, stderr, of, out, func() {
		_, _ = fmt.Fprintf(stdout, "enabled=%t cron=%q keep=%d next=%s last=%s %s\n", out.Enabled, out.Cron, out.Keep, out.NextRunAt, out.LastStatus, out.LastError)
	})
}
