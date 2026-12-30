package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	projectDrillRunning = "running"
	drillPassed         = "passed"
	drillUnknown        = "not known yet"
	drillNotCovered     = "Apps are tested one after another, so calls between apps are not tested. DNS, certificates and outside services are not covered."
	drillPollInterval   = 2 * time.Second
	drillWaitDefault    = 60 * time.Minute
)

var drillReasons = map[string]string{
	"no_backup":                   "there is no backup",
	"backup_target_not_drillable": "its backup target cannot be drilled (local or server target)",
	"no_health_check":             "the app has no health check",
	"external_database":           "an external database is not drilled here",
	"other_server":                "it runs on another server",
	"no_access":                   "you may not run this",
	"engine_unsupported":          "the database engine cannot be drilled",
	"nothing_to_restore":          "it has no data to restore",
	"rehearsal_unavailable":       "apps cannot be rehearsed here (engine, exec, cluster app, image or policy)",
	"low_disk":                    "there is not enough free disk",
	"busy":                        "another run was in the way",
	"restore_failed":              "the restore failed",
	"unhealthy":                   "the restored copy did not become healthy",
	"run_error":                   "the run failed",
	"cancelled":                   "it was cancelled",
	"interrupted":                 "it was interrupted",
	"timed_out":                   "it hit its own time limit",
	"drill_running":               "a drill of this project is already running",
	"drill_running_elsewhere":     "a drill of another project is running",
	"nothing_to_prove":            "nothing can be proven",
}

func drillReason(code string) string {
	// ref: 6a2d315934b9
	if s, ok := drillReasons[code]; ok {
		return s
	}
	return sanitizeServerText(code)
}

// drillFixCommand is the command that addresses a reason, or "" when no command does.
func drillFixCommand(prog, project, kind, name, database, code string) string {
	app, volume, _ := strings.Cut(name, "/")
	switch code {
	case "no_backup", "backup_target_not_drillable":
		target := "--target ID"
		if code == "backup_target_not_drillable" {
			target = "--target REMOTE_TARGET_ID"
		}
		switch kind {
		case "database":
			return fmt.Sprintf("%s backups trigger %s %s", prog, shellWord(name), target)
		case "volume":
			return fmt.Sprintf("%s app-volume-backups trigger %s %s %s", prog, shellWord(app), shellWord(volume), target)
		}
		// An app is proven from the backup of the database it links; unnamed when the server did not say.
		if database == "" {
			return fmt.Sprintf("%s backups trigger DATABASE %s", prog, target)
		}
		return fmt.Sprintf("%s backups trigger %s %s", prog, shellWord(database), target)
	case "no_health_check":
		return fmt.Sprintf("%s apps health set %s --probe readiness --path /healthz", prog, shellWord(app))
	case "low_disk":
		return prog + " janitor run --dry-run"
	case "restore_failed", "unhealthy", "run_error", "busy", "cancelled", "interrupted", "timed_out":
		return fmt.Sprintf("%s projects drill %s", prog, shellWord(project))
	}
	return ""
}

func drillSeconds(n *int64) string {
	if n == nil {
		return drillUnknown
	}
	return (time.Duration(*n) * time.Second).String()
}

func drillTime(s *string) string {
	if s == nil || *s == "" {
		return drillUnknown
	}
	return sanitizeServerText(*s)
}

func printDrillPlan(w io.Writer, prog, project string, plan apiclient.ProjectDrillPlan) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tNAME\tWILL PROVE\tBACKUP\tEXPECTED")
	for _, it := range plan.Items {
		will := "yes"
		if !it.WillProve {
			will = "no"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", it.Kind, sanitizeServerText(it.Name), will, drillTime(it.BackupAt), drillSeconds(it.ExpectedSeconds))
	}
	_ = tw.Flush()
	for _, it := range plan.Items {
		if !it.WillProve {
			printDrillNotProven(w, prog, project, it.Kind, it.Name, it.Database, it.ReasonCode)
		}
	}
	disk := drillUnknown
	if plan.DiskNeededBytes != nil {
		disk = fmt.Sprintf("%d MB", (*plan.DiskNeededBytes+(1<<20)-1)>>20)
	}
	_, _ = fmt.Fprintf(w, "disk needed: %s\n", disk)
	if !plan.CanStart {
		_, _ = fmt.Fprintf(w, "cannot start: %s\n", drillReason(plan.BlockedReason))
	}
	_, _ = fmt.Fprintln(w, drillNotCovered)
	_, _ = fmt.Fprintln(w, "Nothing was started.")
}

func printDrillNotProven(w io.Writer, prog, project, kind, name, database, code string) {
	_, _ = fmt.Fprintf(w, "not proven: %s %s: %s\n", kind, sanitizeServerText(name), drillReason(code))
	if fix := drillFixCommand(prog, project, kind, name, database, code); fix != "" {
		_, _ = fmt.Fprintf(w, "  fix: %s\n", fix)
	}
}

func drillMeasures(w io.Writer, d apiclient.ProjectDrillSummary) {
	_, _ = fmt.Fprintf(w, "drill %s %s: %d proven, %d failed, %d not proven\n", sanitizeServerText(d.ID), sanitizeServerText(d.Status), d.Proven, d.Failed, d.NotProven)
	_, _ = fmt.Fprintf(w, "measured time, one after another: %s. Age of the newest data: %s.\n", drillSeconds(d.MeasuredSeconds), drillSeconds(d.DataAgeSeconds))
}

func printProjectDrill(w io.Writer, prog, project string, d apiclient.ProjectDrill) {
	drillMeasures(w, d.ProjectDrillSummary)
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tNAME\tSTATE\tRESTORE\tSTART\tBACKUP")
	for _, it := range d.Items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", it.Kind, sanitizeServerText(it.Name), sanitizeServerText(it.State),
			drillSeconds(it.RestoreSeconds), drillSeconds(it.StartSeconds), drillTime(it.BackupAt))
	}
	_ = tw.Flush()
	for _, it := range d.Items {
		switch it.State {
		case "failed":
			_, _ = fmt.Fprintf(w, "failed: %s %s: %s\n", it.Kind, sanitizeServerText(it.Name), drillReason(it.ReasonCode))
			if it.RunID != "" && it.Method != nil && *it.Method == "backup_drill" {
				_, _ = fmt.Fprintf(w, "  see: %s backups drill show %s\n", prog, sanitizeServerText(it.RunID))
			}
		case "not_proven":
			printDrillNotProven(w, prog, project, it.Kind, it.Name, "", it.ReasonCode)
		}
	}
	_, _ = fmt.Fprintln(w, drillNotCovered)
}

func printDrillMarkdown(w io.Writer, prog, project string, d apiclient.ProjectDrill) {
	cell := func(s string) string { return strings.ReplaceAll(sanitizeServerText(s), "|", "\\|") }
	_, _ = fmt.Fprintf(w, "# Recovery drill of %s\n\n", cell(project))
	_, _ = fmt.Fprintf(w, "- Result: %s (%d proven, %d failed, %d not proven)\n", cell(d.Status), d.Proven, d.Failed, d.NotProven)
	_, _ = fmt.Fprintf(w, "- Started: %s by %s (%s)\n", cell(d.StartedAt), cell(d.StartedBy), cell(d.Trigger))
	_, _ = fmt.Fprintf(w, "- Finished: %s\n", drillTime(d.FinishedAt))
	_, _ = fmt.Fprintf(w, "- Measured time, one after another: %s\n", drillSeconds(d.MeasuredSeconds))
	_, _ = fmt.Fprintf(w, "- Age of the newest data: %s\n\n", drillSeconds(d.DataAgeSeconds))
	_, _ = fmt.Fprintln(w, "| Kind | Name | State | Restore | Start | Backup | Reason |")
	_, _ = fmt.Fprintln(w, "| --- | --- | --- | --- | --- | --- | --- |")
	var fixes []string
	for _, it := range d.Items {
		reason := ""
		if it.ReasonCode != "" {
			reason = drillReason(it.ReasonCode)
		}
		_, _ = fmt.Fprintf(w, "| %s | %s | %s | %s | %s | %s | %s |\n", it.Kind, cell(it.Name), cell(it.State),
			drillSeconds(it.RestoreSeconds), drillSeconds(it.StartSeconds), drillTime(it.BackupAt), cell(reason))
		if it.State != "not_proven" {
			continue
		}
		if fix := drillFixCommand(prog, project, it.Kind, it.Name, "", it.ReasonCode); fix != "" {
			fixes = append(fixes, fmt.Sprintf("- %s: `%s`", cell(it.Name), fix))
		}
	}
	if len(fixes) > 0 {
		_, _ = fmt.Fprintf(w, "\n## Not proven, how to fix\n\n%s\n", strings.Join(fixes, "\n"))
	}
	_, _ = fmt.Fprintf(w, "\n%s\n", drillNotCovered)
}

// waitProjectDrill follows a drill until it ends or timeout, telling progress what each item does.
func waitProjectDrill(ctx context.Context, c *Client, project, id string, timeout time.Duration, progress io.Writer) (apiclient.ProjectDrill, error) {
	deadline := time.Now().Add(timeout)
	seen := map[string]string{}
	for {
		d, err := c.GetProjectDrill(ctx, project, id)
		if err != nil || d.Status != projectDrillRunning {
			return d, err
		}
		for _, it := range d.Items {
			if key := it.Kind + " " + it.Name; seen[key] != it.State && it.State != "waiting" {
				seen[key] = it.State
				_, _ = fmt.Fprintf(progress, "%s: %s\n", sanitizeServerText(key), sanitizeServerText(it.State))
			}
		}
		if !time.Now().Before(deadline) {
			return d, nil
		}
		time.Sleep(drillPollInterval)
	}
}

func runProjectsDrill(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var plan, wait bool
	var timeout time.Duration
	var result *apiclient.ProjectDrill
	cmd := apiCmd{
		label: "projects drill", usage: projectsDrillUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&plan, "plan", false, "preview what would be proven and start nothing")
			fs.BoolVar(&wait, "wait", false, "follow the drill; exit 0 only when it passed")
			fs.DurationVar(&timeout, "timeout", drillWaitDefault, "with --wait, how long to wait")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			project := resolveProjectID(c, pos[0])
			if plan {
				p, err := c.PlanProjectDrill(ctx, project)
				return p, func(w io.Writer) { printDrillPlan(w, prog, pos[0], p) }, err
			}
			id, err := c.StartProjectDrill(ctx, project)
			if err != nil {
				return nil, nil, err
			}
			if !wait {
				return map[string]string{"id": id}, func(w io.Writer) {
					_, _ = fmt.Fprintf(w, "started drill %s\nfollow it: %s projects drills %s %s\n", id, prog, shellWord(pos[0]), id)
				}, nil
			}
			_, _ = fmt.Fprintf(stderr, "started drill %s\n", id)
			d, err := waitProjectDrill(ctx, c, project, id, timeout, stderr)
			if err != nil {
				return nil, nil, fmt.Errorf("drill %s was started, but following it failed: %w", id, err)
			}
			result = &d
			return d, func(w io.Writer) { printProjectDrill(w, prog, pos[0], d) }, nil
		},
	}
	code := runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
	if code != exitOK || result == nil || result.Status == drillPassed {
		return code
	}
	if result.Status == projectDrillRunning {
		_, _ = fmt.Fprintf(stderr, "%s: projects drill: still running after %s, it goes on by itself\n", prog, timeout)
	}
	return exitCheckFailed
}

func runProjectsDrills(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var markdown bool
	var limit int
	cmd := apiCmd{
		label: "projects drills", usage: projectsDrillUsage, args: 1, optional: 1,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&markdown, "markdown", false, "print one drill as a Markdown report (the newest without an ID)")
			fs.IntVar(&limit, "limit", 0, "how many drills to list")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			project := resolveProjectID(c, pos[0])
			id := ""
			if len(pos) > 1 {
				id = pos[1]
			}
			if id == "" {
				list, err := c.ListProjectDrills(ctx, project, limit)
				if err != nil {
					return nil, nil, err
				}
				if !markdown {
					return list, func(w io.Writer) { printDrillList(w, prog, pos[0], list) }, nil
				}
				if len(list.Items) == 0 {
					return nil, nil, newValidationError("this project has no drill to report yet")
				}
				id = list.Items[0].ID
			}
			d, err := c.GetProjectDrill(ctx, project, id)
			return d, func(w io.Writer) {
				if markdown {
					printDrillMarkdown(w, prog, pos[0], d)
					return
				}
				printProjectDrill(w, prog, pos[0], d)
			}, err
		},
	}
	return runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
}

func printDrillList(w io.Writer, prog, project string, list apiclient.ProjectDrillList) {
	if len(list.Items) == 0 {
		_, _ = fmt.Fprintf(w, "no recovery drill yet\npreview one: %s projects drill %s --plan\n", prog, shellWord(project))
	} else {
		tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tSTARTED\tSTATUS\tPROVEN\tFAILED\tNOT PROVEN\tTIME\tDATA AGE")
		for _, d := range list.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\t%s\t%s\n", sanitizeServerText(d.ID), sanitizeServerText(d.StartedAt), sanitizeServerText(d.Status),
				d.Proven, d.Failed, d.NotProven, drillSeconds(d.MeasuredSeconds), drillSeconds(d.DataAgeSeconds))
		}
		_ = tw.Flush()
	}
	if list.Schedule != nil {
		printDrillSchedule(w, *list.Schedule)
	}
}

func printDrillSchedule(w io.Writer, s apiclient.ProjectDrillSchedule) {
	if s.EveryHours == 0 {
		_, _ = fmt.Fprintln(w, "schedule: off")
	} else {
		_, _ = fmt.Fprintf(w, "schedule: every %s, next due %s\n", sanitizeServerText(s.Every), drillTime(s.NextDueAt))
	}
	if s.LastError != "" {
		_, _ = fmt.Fprintf(w, "last scheduled run did not happen: %s\n", sanitizeServerText(s.LastError))
	}
}

func runProjectsDrillCancel(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runAPICmd(prog, apiCmd{
		label: "projects drill-cancel", usage: projectsDrillUsage, args: 2,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			err := c.CancelProjectDrill(ctx, resolveProjectID(c, pos[0]), pos[1])
			return map[string]string{"cancelled": pos[1]}, func(w io.Writer) { _, _ = fmt.Fprintf(w, "cancelling drill %s\n", pos[1]) }, err
		},
	}, args, stdout, stderr, lookupEnv)
}

func runProjectsDrillSchedule(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var every string
	return runAPICmd(prog, apiCmd{
		label: "projects drill-schedule", usage: projectsDrillUsage, args: 1,
		setup: func(fs *flag.FlagSet) { fs.StringVar(&every, "every", "", "off, 7d or 30d") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			project := resolveProjectID(c, pos[0])
			var s apiclient.ProjectDrillSchedule
			var err error
			if every == "" {
				s, err = c.GetProjectDrillSchedule(ctx, project)
			} else {
				s, err = c.SetProjectDrillSchedule(ctx, project, every)
			}
			return s, func(w io.Writer) { printDrillSchedule(w, s) }, err
		},
	}, args, stdout, stderr, lookupEnv)
}

func projectsDrillUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s projects drill <project> [--plan] [--wait] [--timeout 60m]
  %[1]s projects drills <project> [ID] [--markdown] [--limit N]
  %[1]s projects drill-cancel <project> <ID>
  %[1]s projects drill-schedule <project> [--every off|7d|30d]

A recovery drill restores the newest backups of a project into sealed copies, one
after another, and reports what was proven, how long it took and how old the data
is. Live apps and databases are not touched.
`, prog)
}
