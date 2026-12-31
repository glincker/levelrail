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
	unsavedStatusFound = "found"
	unsavedStatusNone  = "none"
	keepRunRunning     = "running"
	keepRunDone        = "done"
	keepRunStopped     = "stopped"
	keepRunGivenUp     = "given_up"
)

// keepPollEvery is how often a running copy is asked for its state.
var keepPollEvery = 2 * time.Second

func appsUnsavedUsage(prog string) string {
	// ref: 8275790fe62f
	return fmt.Sprintf(`Usage:
  %[1]s apps unsaved [app] [--refresh] [--exit-code]
        files that only live in a container, which the next deploy or restart deletes
  %[1]s apps unsaved keep <app> [--path P]... [--volume NAME]... [--leave-others] [--dry-run] [--yes]
        copy them into new volumes and restart the app with them; without --yes only the plan is shown
  %[1]s apps unsaved keep <app> --start-without-files [--yes]
        last resort for a copy that can no longer be finished: start the app without the files of its old container

The app is stopped while its files are copied, so no write is missed. --volume names go with
--path in the same order. Without --path every folder found is kept. When a copy left the app
stopped, "keep <app> --yes" finishes or undoes it.

--exit-code returns %[3]d when an app would lose files or could not be checked in full.
%[2]s`, prog, commonFlagsHelp, exitCheckFailed)
}

func runAppsUnsaved(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			_, _ = fmt.Fprint(stdout, appsUnsavedUsage(prog))
			return exitOK
		case "keep":
			return runAppsUnsavedKeep(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	app, rest := "", args
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		app, rest = rest[0], rest[1:]
	}
	var refresh, exitFlag bool
	c, code, ok := parseCLICall(prog, "apps unsaved", appsUnsavedUsage(prog), rest, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&refresh, "refresh", false, "check again now")
		fs.BoolVar(&exitFlag, "exit-code", false, "exit with 1 when files would be lost or a check is not complete")
	})
	if !ok {
		return code
	}
	if app == "" {
		app = c.fs.Arg(0)
	}
	ctx := context.Background()
	var safe bool
	if app == "" {
		fleet, err := c.client.ListUnsavedData(ctx, refresh)
		if err != nil {
			return c.fail(fmt.Errorf("list unsaved files: %w", err))
		}
		safe = fleet.Found == 0 && fleet.NotChecked == 0
		code = c.render(fleet, func() { printUnsavedFleet(stdout, prog, fleet) })
	} else {
		data, err := c.client.GetUnsavedData(ctx, app, refresh)
		if err != nil {
			return c.fail(fmt.Errorf("unsaved files of %q: %w", app, err))
		}
		safe = data.Status == unsavedStatusNone
		code = c.render(data, func() { printUnsavedData(stdout, prog, data) })
	}
	if code == exitOK && exitFlag && !safe {
		return exitCheckFailed
	}
	return code
}

// keepFilesOutput is the one JSON document of "apps unsaved keep".
type keepFilesOutput struct {
	Applied bool                    `json:"applied"`
	Plan    apiclient.KeepFilesPlan `json:"plan"`
	Run     *apiclient.KeepFilesRun `json:"run,omitempty"`
}

func runAppsUnsavedKeep(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	app, rest := "", args
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		app, rest = rest[0], rest[1:]
	}
	var paths, volumes stringListFlag
	var leave, dryRun, yes, giveUp bool
	c, code, ok := parseCLICall(prog, "apps unsaved keep", appsUnsavedUsage(prog), rest, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.Var(&paths, "path", "folder to keep, repeatable (default: every folder found)")
		fs.Var(&volumes, "volume", "name of the new volume, repeatable in the order of --path")
		fs.BoolVar(&leave, "leave-others", false, "accept that folders not listed with --path are deleted")
		fs.BoolVar(&dryRun, "dry-run", false, "show the plan and change nothing")
		fs.BoolVar(&yes, "yes", false, "copy the files and restart the app")
		fs.BoolVar(&giveUp, "start-without-files", false, "start an app that a copy left stopped, without the files of its old container")
	})
	if !ok {
		return code
	}
	if app == "" {
		app = c.fs.Arg(0)
	}
	if app == "" {
		return c.invalid("say which app: %s apps unsaved keep <app>", prog)
	}
	if len(volumes) > len(paths) {
		return c.invalid("give a --path for every --volume")
	}
	if giveUp {
		if len(paths) > 0 || leave {
			return c.invalid("--start-without-files takes no --path, --volume or --leave-others")
		}
		return giveUpFiles(context.Background(), c, prog, app, yes && !dryRun)
	}
	req := apiclient.KeepFilesRequest{LeaveOthers: leave}
	for i, p := range paths {
		f := apiclient.KeepFilesFolder{Path: p}
		if i < len(volumes) {
			f.Volume = volumes[i]
		}
		req.Folders = append(req.Folders, f)
	}
	ctx := context.Background()
	if yes && !dryRun {
		// A copy that could not start the app again is finished without a new plan.
		if data, err := c.client.GetUnsavedData(ctx, app, false); err == nil && data.Run != nil && data.Run.State == keepRunStopped {
			run, err := c.client.KeepFiles(ctx, app, apiclient.KeepFilesRequest{})
			if err != nil {
				return c.fail(fmt.Errorf("start %q again: %w", app, err))
			}
			return finishKeep(ctx, c, prog, app, apiclient.KeepFilesPlan{App: app}, run)
		}
	}
	plan, err := c.client.PlanKeepFiles(ctx, app, req)
	if err != nil {
		return c.fail(fmt.Errorf("plan for %q: %w", app, err))
	}
	if !yes || dryRun {
		return c.render(keepFilesOutput{Plan: plan.Plan}, func() {
			printKeepPlan(stdout, plan.Plan)
			_, _ = fmt.Fprintln(stdout, "\nplan only, nothing changed. Run it again with --yes to keep the files.")
		})
	}
	if !c.jsonOut {
		printKeepPlan(stderr, plan.Plan)
	}
	// The folders and names of the plan are sent back, so a suggestion cannot change in between.
	req.PlanHash, req.Folders = plan.Hash, nil
	for _, f := range plan.Plan.Folders {
		req.Folders = append(req.Folders, apiclient.KeepFilesFolder{Path: f.Path, Volume: f.Volume})
	}
	run, err := c.client.KeepFiles(ctx, app, req)
	if err != nil {
		return c.fail(fmt.Errorf("keep files of %q: %w", app, err))
	}
	return finishKeep(ctx, c, prog, app, plan.Plan, run)
}

// giveUpFiles shows what is lost and starts the app without it once confirmed.
func giveUpFiles(ctx context.Context, c cliCall, prog, app string, confirmed bool) int {
	data, err := c.client.GetUnsavedData(ctx, app, false)
	if err != nil {
		return c.fail(fmt.Errorf("unsaved files of %q: %w", app, err))
	}
	if data.GiveUpHash == "" || data.Run == nil {
		return c.invalid("no copy of %q has to be given up: try to finish it with %s apps unsaved keep %s --yes", app, prog, app)
	}
	if !confirmed {
		return c.render(keepFilesOutput{Plan: apiclient.KeepFilesPlan{App: app}, Run: data.Run}, func() {
			_, _ = fmt.Fprintln(c.stdout, sanitizeServerText(data.Run.Message))
			_, _ = fmt.Fprintln(c.stdout, "nothing changed. Run it again with --yes to start the app without these files.")
		})
	}
	run, err := c.client.KeepFiles(ctx, app, apiclient.KeepFilesRequest{GiveUp: true, PlanHash: data.GiveUpHash})
	if err != nil {
		return c.fail(fmt.Errorf("start %q without its files: %w", app, err))
	}
	return finishKeep(ctx, c, prog, app, apiclient.KeepFilesPlan{App: app}, run)
}

func finishKeep(ctx context.Context, c cliCall, prog, app string, plan apiclient.KeepFilesPlan, run apiclient.KeepFilesRun) int {
	run, err := waitKeepRun(ctx, c, app, run)
	if err != nil {
		return c.fail(err)
	}
	done := run.State == keepRunDone
	code := c.render(keepFilesOutput{Applied: done, Plan: plan, Run: &run}, func() {
		_, _ = fmt.Fprintf(c.stdout, "%s: %s\n", app, sanitizeServerText(run.Message))
		if done {
			_, _ = fmt.Fprintf(c.stdout, "back the new volume up on a schedule: %s app-volume-backups schedule set --help\n", prog)
		}
	})
	if code == exitOK && !done && run.State != keepRunGivenUp {
		return exitAPIError
	}
	return code
}

// waitKeepRun follows this run only. Another run's record means this one's outcome is not known.
func waitKeepRun(ctx context.Context, c cliCall, app string, run apiclient.KeepFilesRun) (apiclient.KeepFilesRun, error) {
	step := ""
	for run.State == keepRunRunning {
		if run.Step != step && !c.jsonOut {
			step = run.Step
			_, _ = fmt.Fprintf(c.stderr, "%s...\n", sanitizeServerText(step))
		}
		time.Sleep(keepPollEvery)
		data, err := c.client.GetUnsavedData(ctx, app, false)
		if err != nil {
			return run, fmt.Errorf("the copy was started but its state could not be read, see apps unsaved %s: %w", app, err)
		}
		if data.Run == nil || data.Run.ID != run.ID {
			return run, fmt.Errorf("the server lost track of this copy, see apps unsaved %s", app)
		}
		run = *data.Run
	}
	return run, nil
}

func unsavedSize(bytes int64, atLeast bool) string {
	if atLeast {
		return "at least " + humanBytes(bytes)
	}
	return humanBytes(bytes)
}

func printUnsavedFleet(out io.Writer, prog string, f apiclient.UnsavedDataFleet) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tRESULT\tFOLDERS\tSIZE\tCHECKED")
	for _, it := range f.Items {
		size, result := "-", strings.ReplaceAll(it.Status, "_", " ")
		if it.Status == unsavedStatusFound {
			size, result = unsavedSize(it.Bytes, it.AtLeast), "deleted by the next deploy"
		}
		if it.Code != "" {
			result += " (" + strings.ReplaceAll(it.Code, "_", " ") + ")"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\n", sanitizeServerText(it.App), sanitizeServerText(result), it.Folders, size, dashIfEmpty(it.CheckedAt))
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(out, "%d with files the next deploy deletes, %d not checked in full\n", f.Found, f.NotChecked)
	if f.Checking {
		_, _ = fmt.Fprintf(out, "a check is running, ask again in a moment: %s apps unsaved\n", prog)
	}
}

func printUnsavedData(out io.Writer, prog string, d apiclient.UnsavedData) {
	_, _ = fmt.Fprintln(out, sanitizeServerText(d.Summary))
	printUnsavedFolders(out, append(append([]apiclient.UnsavedFolder{}, d.Folders...), d.Blocked...))
	if d.Unchecked > 0 {
		_, _ = fmt.Fprintf(out, "%d files could not be looked at\n", d.Unchecked)
	}
	if d.Run != nil {
		_, _ = fmt.Fprintf(out, "last copy: %s %s\n", sanitizeServerText(d.Run.State), sanitizeServerText(d.Run.Message))
	}
	switch {
	case d.GiveUpHash != "":
		_, _ = fmt.Fprintf(out, "start it without these files: %s apps unsaved keep %s --start-without-files\n", prog, sanitizeServerText(d.App))
	case d.Run != nil && d.Run.State == keepRunStopped:
		_, _ = fmt.Fprintf(out, "try again: %s apps unsaved keep %s --yes\n", prog, sanitizeServerText(d.App))
	case d.CanKeep:
		_, _ = fmt.Fprintf(out, "keep them: %s apps unsaved keep %s\n", prog, sanitizeServerText(d.App))
	case d.Refused != "":
		_, _ = fmt.Fprintf(out, "cannot be kept now: %s\n", sanitizeServerText(d.Refused))
	}
}

func printUnsavedFolders(out io.Writer, folders []apiclient.UnsavedFolder) {
	if len(folders) == 0 {
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "FOLDER\tKIND\tFILES\tSIZE\tLAST WRITE\tNOTE")
	for _, f := range folders {
		note := ""
		if f.Blocked != "" {
			note = "no volume possible: " + strings.ReplaceAll(f.Blocked, "_", " ")
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\t%s\n", sanitizeServerText(f.Path), strings.ReplaceAll(sanitizeServerText(f.Reason), "_", " "), f.Files, unsavedSize(f.Bytes, f.AtLeast), dashIfEmpty(f.LastWrite), dashIfEmpty(note))
	}
	_ = tw.Flush()
}

func printKeepPlan(out io.Writer, p apiclient.KeepFilesPlan) {
	_, _ = fmt.Fprintf(out, "%s: container %s of %s\n", sanitizeServerText(p.App), sanitizeServerText(p.Container), sanitizeServerText(p.Image))
	for _, v := range p.VolumesNow {
		_, _ = fmt.Fprintf(out, "  stays  volume %s on %s\n", sanitizeServerText(v.Name), sanitizeServerText(v.Path))
	}
	for _, f := range p.Folders {
		_, _ = fmt.Fprintf(out, "  keep   %s (%d files, %s) on new volume %s\n", sanitizeServerText(f.Path), f.Files, unsavedSize(f.Bytes, f.AtLeast), sanitizeServerText(f.Volume))
	}
	for _, f := range p.Lost {
		_, _ = fmt.Fprintf(out, "  LOST   %s (%d files, %s)\n", sanitizeServerText(f.Path), f.Files, unsavedSize(f.Bytes, f.AtLeast))
	}
	_, _ = fmt.Fprintf(out, "needs %s of disk space while it runs, %s is free\n", humanBytes(p.NeedBytes), humanBytes(p.FreeBytes))
	for _, n := range p.Notes {
		_, _ = fmt.Fprintf(out, "- %s\n", sanitizeServerText(n.Message))
	}
	for _, d := range p.Declare {
		_, _ = fmt.Fprintf(out, "\n%s:\n", sanitizeServerText(d.File))
		for line := range strings.Lines(d.Text) {
			_, _ = fmt.Fprintln(out, sanitizeServerText(line))
		}
	}
}
