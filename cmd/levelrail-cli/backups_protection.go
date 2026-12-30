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

// protectionCmd bundles one backups subcommand's flag set and the common
// API flags so each handler below stays a few lines.
type protectionCmd struct {
	prog, label string
	fs          *flag.FlagSet
	ptrs        apiFlagPtrs
	stdout      io.Writer
	stderr      io.Writer
	lookupEnv   func(string) (string, bool)
	usage       string

	client  *Client
	jsonOut bool
	of      outputFlags
}

func newProtectionCmd(prog, label, usage string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) *protectionCmd {
	fs, t, a, p, j, o, q := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	c := &protectionCmd{prog: prog, label: label, fs: fs, ptrs: apiFlagPtrs{t, a, p, j, o, q}, stdout: stdout, stderr: stderr, lookupEnv: lookupEnv, usage: usage}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	return c
}

// parse parses flags and builds the client. ok is false once a message was
// written and the caller should return exit.
func (c *protectionCmd) parse(args []string, wantArgs int) (rest []string, exit int, ok bool) {
	token, apiURL, profile, jsonOut, of, exit, ok := parseAPIFlags(c.fs, args, c.ptrs, c.prog, c.stderr)
	if !ok {
		return nil, exit, false
	}
	rest = c.fs.Args()
	if len(rest) != wantArgs {
		_, _ = fmt.Fprintf(c.stderr, "%s: %s takes %d positional argument(s)\n\n", c.prog, c.label, wantArgs)
		c.fs.Usage()
		return nil, exitUsage, false
	}
	c.client = apiClientFromFlags(c.prog, apiURL, token, profile, c.lookupEnv)
	c.jsonOut, c.of = jsonOut, of
	return rest, exitOK, true
}

func (c *protectionCmd) fail(err error) int { return reportError(c.stdout, c.stderr, c.jsonOut, err) }

func (c *protectionCmd) render(v any, table func()) int {
	return writeResult(c.stdout, c.stderr, c.of, v, table)
}

// runBackupsHealth implements "backups health": GET /api/v1/backups/health.
func runBackupsHealth(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "backups health", backupsHealthUsage(prog), stdout, stderr, lookupEnv)
	if _, exit, ok := c.parse(args, 0); !ok {
		return exit
	}
	h, err := c.client.BackupHealth(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("backup health: %w", err))
	}
	return c.render(h, func() {
		printBackupHealth(stdout, h)
		// Posture is extra context: a failure to read it must not hide the health table.
		if p, err := c.client.BackupPosture(context.Background()); err == nil {
			printBackupPosture(stdout, p)
		}
		// The control plane's own backup copy: a missing or unreadable status is not an error here.
		if dr, err := c.client.GetControlPlaneDR(context.Background()); err == nil {
			printControlPlaneCopy(stdout, dr)
		}
	})
}

func printBackupPosture(out io.Writer, p apiclient.BackupPosture) {
	if p.Summary.Total == 0 {
		return
	}
	_, _ = fmt.Fprintf(out, "\nRecovery posture: %d ok, %d over target, %d unprotected, %d not measured yet\n", p.Summary.OK, p.Summary.OverTarget, p.Summary.Unprotected, p.Summary.NoData)
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RESOURCE\tPOSTURE\tRPO (DATA AT RISK)\tRTO (LAST DRILL)")
	for _, r := range p.Resources {
		name := r.Name
		if r.Kind == "volume" {
			name = r.AppName + "/" + r.Name
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", name, r.State, postureSeconds(r.RPOSeconds, r.TargetRPOSeconds), postureSeconds(r.RTOSeconds, r.TargetRTOSeconds))
	}
	_ = tw.Flush()
}

func postureSeconds(v *int64, target int64) string {
	if v == nil {
		return "-"
	}
	out := (time.Duration(*v) * time.Second).String()
	if target > 0 {
		out += " (target " + (time.Duration(target) * time.Second).String() + ")"
	}
	return out
}

func printBackupHealth(out io.Writer, h apiclient.BackupHealthResponse) {
	if len(h.Resources) == 0 {
		_, _ = fmt.Fprintln(out, "no backed up resources")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RESOURCE\tSTATE\tLAST BACKUP\tLAST VERIFIED RESTORE\tSIZE\tENCRYPTED\tNEXT RUN")
	for _, r := range h.Resources {
		name := r.ResourceName
		if r.Kind == "volume" {
			name = r.AppName + "/" + r.ResourceName
		}
		lastBackup, lastRestore := "-", "never"
		if r.LastBackup != nil {
			lastBackup = r.LastBackup.At
		}
		if r.LastVerifiedRestore != nil {
			lastRestore = r.LastVerifiedRestore.At
		}
		state := r.State
		if r.StateReason != "" {
			state += " (" + r.StateReason + ")"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%t\t%s\n", name, state, lastBackup, lastRestore, r.TotalBytes, r.Encrypted, orDash(r.NextRun))
	}
	_ = tw.Flush()
	for _, t := range h.Targets {
		if t.Warning != "" {
			_, _ = fmt.Fprintf(out, "\ntarget %s (%s): %s\n", t.TargetID, t.Level, t.Warning)
		}
	}
	if !h.Encryption.Enabled {
		_, _ = fmt.Fprintln(out, "\nnew volume backups are compressed but not encrypted (APP_BACKUP_ENCRYPTION=off)")
	}
}

func backupsHealthUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backups health [flags]

Shows every backed up database and app volume with its last backup, last
verified restore (a drill that proved a restore works), size, encryption
and next scheduled run, plus bucket protection warnings.

Flags:
  --token string     API token (default: %[2]s env var, then the credentials file)
  --api-url string  control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string  named credentials profile to read
  --json              print the result as JSON to stdout, nothing else
  --output string   output format: json, ndjson, yaml, table, wide, text or name
  --query string    JMESPath expression to filter the result before printing
  -h, --help        show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// runBackupsProtection implements "backups protection [--refresh]".
func runBackupsProtection(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	usage := fmt.Sprintf("Usage:\n  %s backups protection [--refresh] [flags]\n\nShows whether each backup bucket has object lock or versioning. --refresh probes the buckets now.\n", prog)
	c := newProtectionCmd(prog, "backups protection", usage, stdout, stderr, lookupEnv)
	var refresh bool
	c.fs.BoolVar(&refresh, "refresh", false, "probe every bucket now instead of reading the last result")
	if _, exit, ok := c.parse(args, 0); !ok {
		return exit
	}
	var targets []apiclient.TargetProtectionResource
	var err error
	if refresh {
		targets, err = c.client.RefreshBackupProtection(context.Background(), nil)
	} else {
		var h apiclient.BackupHealthResponse
		h, err = c.client.BackupHealth(context.Background())
		targets = h.Targets
	}
	if err != nil {
		return c.fail(fmt.Errorf("backup bucket protection: %w", err))
	}
	return c.render(targets, func() {
		if len(targets) == 0 {
			_, _ = fmt.Fprintln(stdout, "no backup targets probed yet (use --refresh)")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "TARGET\tLEVEL\tOBJECT LOCK\tVERSIONING\tKEY CAN DELETE\tCHECKED")
		for _, t := range targets {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%t\t%s\t%t\t%s\n", t.TargetID, t.Level, t.ObjectLock, orDash(t.Versioning), t.CanDelete, t.CheckedAt)
			if t.Warning != "" {
				_, _ = fmt.Fprintf(tw, "\t%s\n", t.Warning)
			}
			if t.ProbeError != "" {
				_, _ = fmt.Fprintf(tw, "\tprobe failed: %s\n", t.ProbeError)
			}
		}
		_ = tw.Flush()
	})
}

// runBackupsDrill implements "backups drill run|list|show".
func runBackupsDrill(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stderr, backupsDrillUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "run":
		return runBackupsDrillRun(prog, args[1:], stdout, stderr, lookupEnv)
	case "list":
		return runBackupsDrillList(prog, args[1:], stdout, stderr, lookupEnv)
	case "show":
		return runBackupsDrillShow(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if args[0] == "--all" {
		return runBackupsDrillAll(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if !strings.HasPrefix(args[0], "-") {
		return runBackupsDrillLatest(prog, args, stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown backups drill subcommand %q\n\n%s", prog, args[0], backupsDrillUsage(prog))
	return exitUsage
}

func backupsDrillUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backups drill run --backup ID [--wait] [flags]   restore a backup into a scratch resource, validate it, destroy it
  %[1]s backups drill list [--app A --volume V | --database D] [--limit N]   drill history
  %[1]s backups drill <app|bkt_ID|control-plane> [--volume V]   drill the latest backup of an app volume, a target or the control plane
  %[1]s backups drill --all [--timeout D]                drill every app with remote backups, one after another, and print the age of its newest backup
  %[1]s backups drill show <drill-id>                    one drill's checks and error

A drill proves a restore works. A failed drill exits non-zero.
`, prog)
}

func runBackupsDrillRun(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "backups drill run", backupsDrillUsage(prog), stdout, stderr, lookupEnv)
	var backupID string
	var wait bool
	var timeout time.Duration
	c.fs.StringVar(&backupID, "backup", "", "id of a succeeded backup to drill (required)")
	c.fs.BoolVar(&wait, "wait", true, "wait for the drill to finish and exit non-zero when it fails")
	c.fs.DurationVar(&timeout, "timeout", 30*time.Minute, "how long --wait polls")
	if _, exit, ok := c.parse(args, 0); !ok {
		return exit
	}
	if backupID == "" {
		return c.fail(newValidationError("--backup is required"))
	}
	ctx := context.Background()
	id, err := c.client.StartBackupDrill(ctx, backupID)
	if err != nil {
		return c.fail(fmt.Errorf("start drill of backup %q: %w", backupID, err))
	}
	if !wait {
		return c.render(map[string]string{"id": id, "backup_id": backupID}, func() {
			_, _ = fmt.Fprintf(stdout, "drill %s started; check \"%s backups drill show %s\"\n", id, prog, id)
		})
	}
	deadline := time.Now().Add(timeout)
	for {
		d, err := c.client.GetBackupDrill(ctx, id)
		if err != nil {
			return c.fail(fmt.Errorf("read drill %q: %w", id, err))
		}
		if d.Status != "running" {
			code := c.render(d, func() { printDrill(stdout, d) })
			if code == exitOK && d.Status != "passed" {
				return exitCheckFailed
			}
			return code
		}
		if time.Now().After(deadline) {
			return c.fail(fmt.Errorf("drill %q is still running after %s", id, timeout))
		}
		time.Sleep(2 * time.Second)
	}
}

func printDrill(out io.Writer, d apiclient.BackupDrillResource) {
	_, _ = fmt.Fprintf(out, "drill %s: %s (stage %s, %d ms)\n", d.ID, d.Status, d.Stage, d.DurationMS)
	_, _ = fmt.Fprintf(out, "  object present and complete: %t\n  checksum matches:            %t\n  restored into scratch:       %t\n  restored content matches:    %t\n  files: %d  bytes: %d\n", d.ObjectOK, d.ChecksumOK, d.RestoreOK, d.ContentOK, d.Files, d.Bytes)
	if d.Error != "" {
		_, _ = fmt.Fprintf(out, "  error: %s\n", d.Error)
	}
}

func runBackupsDrillShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "backups drill show", backupsDrillUsage(prog), stdout, stderr, lookupEnv)
	rest, exit, ok := c.parse(args, 1)
	if !ok {
		return exit
	}
	d, err := c.client.GetBackupDrill(context.Background(), rest[0])
	if err != nil {
		return c.fail(fmt.Errorf("read drill %q: %w", rest[0], err))
	}
	return c.render(d, func() { printDrill(stdout, d) })
}

func runBackupsDrillList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "backups drill list", backupsDrillUsage(prog), stdout, stderr, lookupEnv)
	var app, volume, database string
	var limit int
	c.fs.StringVar(&app, "app", "", "only drills of this app's volumes")
	c.fs.StringVar(&volume, "volume", "", "only drills of this volume")
	c.fs.StringVar(&database, "database", "", "only drills of this database")
	c.fs.IntVar(&limit, "limit", 20, "max drills to return")
	if _, exit, ok := c.parse(args, 0); !ok {
		return exit
	}
	drills, err := c.client.ListBackupDrills(context.Background(), app, volume, database, limit)
	if err != nil {
		return c.fail(fmt.Errorf("list drills: %w", err))
	}
	return c.render(drills, func() {
		if len(drills) == 0 {
			_, _ = fmt.Fprintln(stdout, "no drills yet")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tRESOURCE\tTRIGGER\tSTATUS\tSTAGE\tFILES\tSTARTED\tERROR")
		for _, d := range drills {
			res := d.DatabaseName
			if d.ResourceKind == "volume" {
				res = d.ServiceName + "/" + d.VolumeName
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n", d.ID, res, d.Trigger, d.Status, d.Stage, d.Files, d.StartedAt, d.Error)
		}
		_ = tw.Flush()
	})
}

// runBackupsVolumes implements "backups volumes list|policy|recipe|restore".
func runBackupsVolumes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stderr, backupsVolumesUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "list":
		return runBackupsVolumesList(prog, args[1:], stdout, stderr, lookupEnv)
	case "policy":
		return runBackupsVolumesPolicy(prog, args[1:], stdout, stderr, lookupEnv)
	case "recipe":
		return runBackupsVolumesRecipe(prog, args[1:], stdout, stderr, lookupEnv)
	case "restore":
		return runBackupsVolumesRestore(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown backups volumes subcommand %q\n\n%s", prog, args[0], backupsVolumesUsage(prog))
	return exitUsage
}

func backupsVolumesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backups volumes list <app> <volume> [flags]       backup history of one app volume
  %[1]s backups volumes policy get <app> <volume>         show retention counts and hooks
  %[1]s backups volumes policy set <app> <volume> [--retain-daily N --retain-weekly N --retain-monthly N --pre-hook CMD --post-hook CMD --clear-pre-hook --clear-post-hook --pause|--no-pause --exclude PATH ... --clear-excludes --dry-run]
  %[1]s backups volumes recipe <app> <volume> [--apply FINGERPRINT]
                                                         show the template's backup recipe and its commands, then apply what was shown
  %[1]s backups volumes restore <app> <volume> --backup ID [--new-volume|--new-volume-name NAME] [--target-app APP] [--node NODE]
                                                         restore into a NEW volume (never overwrites), optionally for another app or on another node.
                                                         A chosen NAME must start with app-<app>- (the target app with --target-app)
To run one volume backup now: %[1]s app-volume-backups trigger <app> <volume> --target ID
To check that a backup restores: %[1]s app-volume-backups verify <app> <volume> (see "%[1]s app-volume-backups --help")
`+"Policy set merges: flags you omit keep the stored value. Clear a hook with --clear-pre-hook or --clear-post-hook.\nRepeat --exclude for every path backups should leave out, such as cache or logs/*.log; the list given replaces the stored one. --dry-run shows how much it covers and saves nothing.\n"+``, prog)
}

func runBackupsVolumesList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "backups volumes list", backupsVolumesUsage(prog), stdout, stderr, lookupEnv)
	var limit int
	c.fs.IntVar(&limit, "limit", 0, "max backups to return")
	rest, exit, ok := c.parse(args, 2)
	if !ok {
		return exit
	}
	rows, err := c.client.ListVolumeBackups(context.Background(), rest[0], rest[1], apiclient.ListBackupsOptions{Limit: limit})
	if err != nil {
		return c.fail(fmt.Errorf("list backups of %s/%s: %w", rest[0], rest[1], err))
	}
	return c.render(rows, func() { printAllBackupHistoryTable(stdout, rows) })
}

func runBackupsVolumesPolicy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || (args[0] != "get" && args[0] != "set") {
		_, _ = fmt.Fprint(stderr, backupsVolumesUsage(prog))
		return exitUsage
	}
	verb := args[0]
	c := newProtectionCmd(prog, "backups volumes policy "+verb, backupsVolumesUsage(prog), stdout, stderr, lookupEnv)
	var p apiclient.VolumeBackupPolicyResource
	var pause, noPause, clearPre, clearPost, clearExcludes, dryRun bool
	var excludes repeatedFlag
	if verb == "set" {
		c.fs.IntVar(&p.RetainDaily, "retain-daily", 0, "keep the newest backup of each of the last N days")
		c.fs.IntVar(&p.RetainWeekly, "retain-weekly", 0, "keep the newest backup of each of the last N weeks")
		c.fs.IntVar(&p.RetainMonthly, "retain-monthly", 0, "keep the newest backup of each of the last N months")
		c.fs.StringVar(&p.PreHook, "pre-hook", "", "shell command run inside the app container before the archive")
		c.fs.StringVar(&p.PostHook, "post-hook", "", "shell command run inside the app container after the archive")
		c.fs.BoolVar(&pause, "pause", false, "pause the app container while the archive streams")
		c.fs.BoolVar(&noPause, "no-pause", false, "stop pausing the app container")
		c.fs.BoolVar(&clearPre, "clear-pre-hook", false, "remove the stored pre-hook")
		c.fs.BoolVar(&clearPost, "clear-post-hook", false, "remove the stored post-hook (never leave a save-off pre-hook without its post-hook)")
		c.fs.Var(&excludes, "exclude", "path inside the volume that backups leave out, * is the only wildcard (repeatable, replaces the stored list)")
		c.fs.BoolVar(&clearExcludes, "clear-excludes", false, "back up the whole volume again")
		c.fs.BoolVar(&dryRun, "dry-run", false, "show what the exclude paths cover right now and save nothing")
	}
	rest, exit, ok := c.parse(args[1:], 2)
	if !ok {
		return exit
	}
	ctx := context.Background()
	var out apiclient.VolumeBackupPolicyResource
	var err error
	if verb == "get" {
		out, err = c.client.GetVolumeBackupPolicy(ctx, rest[0], rest[1])
	} else {
		if (p.PreHook != "" && clearPre) || (p.PostHook != "" && clearPost) || (pause && noPause) || (len(excludes) > 0 && clearExcludes) {
			return c.fail(newValidationError("conflicting flags: a hook flag or --exclude with its --clear flag, or --pause with --no-pause"))
		}
		set := map[string]bool{}
		c.fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
		// The API replaces the whole policy, so merge here: omitted flags keep their stored value.
		cur, getErr := c.client.GetVolumeBackupPolicy(ctx, rest[0], rest[1])
		if getErr != nil {
			return c.fail(fmt.Errorf("backup policy of %s/%s: read current policy: %w", rest[0], rest[1], getErr))
		}
		p = mergeVolumePolicy(cur, p, set, clearPre, clearPost, pause, noPause)
		if len(excludes) > 0 {
			p.Excludes = (*[]string)(&excludes)
		}
		if clearExcludes {
			p.Excludes = &[]string{}
		}
		if dryRun {
			return c.checkExcludes(ctx, rest[0], rest[1], excludeList(p))
		}
		out, err = c.client.SetVolumeBackupPolicy(ctx, rest[0], rest[1], p)
	}
	if err != nil {
		return c.fail(fmt.Errorf("backup policy of %s/%s: %w", rest[0], rest[1], err))
	}
	return c.render(out, func() {
		_, _ = fmt.Fprintf(stdout, "retain daily %d, weekly %d, monthly %d\npre-hook: %s\npost-hook: %s\nquiesce: %s\nleft out: %s\n",
			out.RetainDaily, out.RetainWeekly, out.RetainMonthly, orDash(out.PreHook), orDash(out.PostHook), orDash(out.Quiesce), orDash(strings.Join(excludeList(out), ", ")))
	})
}

func excludeList(p apiclient.VolumeBackupPolicyResource) []string {
	if p.Excludes == nil {
		return nil
	}
	return *p.Excludes
}

// checkExcludes prints what the paths would leave out of the next backup.
func (c *protectionCmd) checkExcludes(ctx context.Context, app, volume string, paths []string) int {
	check, err := c.client.CheckVolumeExcludes(ctx, app, volume, paths)
	if err != nil {
		return c.fail(fmt.Errorf("check exclude paths of %s/%s: %w", app, volume, err))
	}
	return c.render(check, func() {
		for _, r := range check.Rules {
			_, _ = fmt.Fprintf(c.stdout, "%s: %d files, %s\n", r.Path, r.Files, humanBytes(r.Bytes))
		}
		_, _ = fmt.Fprintf(c.stdout, "dry run: %d of %d files (%s of %s) would be left out. Nothing was saved.\n",
			check.Excluded.Files, check.Total.Files, humanBytes(check.Excluded.Bytes), humanBytes(check.Total.Bytes))
	})
}

// mergeVolumePolicy overlays the flags that were given onto the stored policy.
func mergeVolumePolicy(cur, in apiclient.VolumeBackupPolicyResource, set map[string]bool, clearPre, clearPost, pause, noPause bool) apiclient.VolumeBackupPolicyResource {
	if set["retain-daily"] {
		cur.RetainDaily = in.RetainDaily
	}
	if set["retain-weekly"] {
		cur.RetainWeekly = in.RetainWeekly
	}
	if set["retain-monthly"] {
		cur.RetainMonthly = in.RetainMonthly
	}
	if set["pre-hook"] {
		cur.PreHook = in.PreHook
	}
	if set["post-hook"] {
		cur.PostHook = in.PostHook
	}
	if clearPre {
		cur.PreHook = ""
	}
	if clearPost {
		cur.PostHook = ""
	}
	if pause {
		cur.Quiesce = "pause"
	}
	if noPause {
		cur.Quiesce = ""
	}
	return cur
}

func runBackupsVolumesRestore(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "backups volumes restore", backupsVolumesUsage(prog), stdout, stderr, lookupEnv)
	var req apiclient.VolumeRestoreToRequest
	c.fs.StringVar(&req.BackupID, "backup", "", "id of the volume backup to restore (required)")
	c.fs.StringVar(&req.NewVolumeName, "new-volume", "", "name of the new volume, must start with app-<app>- (the target app's with --target-app; default: generated)")
	c.fs.StringVar(&req.NewVolumeName, "new-volume-name", "", "alias of --new-volume")
	c.fs.StringVar(&req.TargetApp, "target-app", "", "name the new volume for this app so deploying it picks the data up")
	c.fs.StringVar(&req.NodeID, "node", "", "restore onto this node instead of the source app's node")
	rest, exit, ok := c.parse(args, 2)
	if !ok {
		return exit
	}
	if req.BackupID == "" {
		return c.fail(newValidationError("--backup is required"))
	}
	out, err := c.client.RestoreVolumeTo(context.Background(), rest[0], rest[1], req)
	if err != nil {
		return c.fail(fmt.Errorf("restore %s/%s: %w", rest[0], rest[1], err))
	}
	return c.render(out, func() {
		_, _ = fmt.Fprintf(stdout, "restoring into new volume %q (restore %s); follow it with \"%s app-volume-backups clone-restores %s %s\"\n", out.NewVolumeName, out.ID, prog, rest[0], rest[1])
	})
}

func backupsRestoreAppUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backups restore-app <app> --node NODE [--dry-run] [--no-wait] [--timeout D] [flags]
                                                         restore the newest backup of every volume and linked database of an app as NEW resources on NODE (never overwrites)
                                                         waits for each item; exit 5 if one fails, 6 on timeout (default LEVELRAIL_RESTORE_WAIT_TIMEOUT, else 30m)
`, prog)
}

// runBackupsRestoreApp implements "backups restore-app": POST /api/v1/apps/{name}/restore-to-node.
func runBackupsRestoreApp(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "backups restore-app", backupsRestoreAppUsage(prog), stdout, stderr, lookupEnv)
	var req apiclient.AppRestoreToNodeRequest
	c.fs.StringVar(&req.NodeID, "node", "", "node to restore onto (required)")
	c.fs.BoolVar(&req.DryRun, "dry-run", false, "show what would be restored without creating anything")
	noWait := c.fs.Bool("no-wait", false, "return once the restores are started instead of following them")
	timeout := c.fs.Duration("timeout", 0, "how long to wait (default LEVELRAIL_RESTORE_WAIT_TIMEOUT, else 30m)")
	rest, exit, ok := c.parse(args, 1)
	if !ok {
		return exit
	}
	if req.NodeID == "" {
		return c.fail(newValidationError("--node is required"))
	}
	out, err := c.client.RestoreAppToNode(context.Background(), rest[0], req)
	if err != nil {
		return c.fail(fmt.Errorf("restore %s to %s: %w", rest[0], req.NodeID, err))
	}
	code := exitOK
	if !req.DryRun && !*noWait {
		if *timeout <= 0 {
			*timeout = envDurationOr(c.lookupEnv, envRestoreWaitTimeout, 30*time.Minute)
		}
		interval := envDurationOr(c.lookupEnv, envRestorePollInterval, 3*time.Second)
		if code, err = waitRestoreItems(context.Background(), c.client, rest[0], out.Items, interval, *timeout, c.stderr); err != nil {
			return c.fail(fmt.Errorf("follow restore of %s: %w", rest[0], err))
		}
	}
	if rc := c.render(out, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "KIND\tSOURCE\tNEW NAME\tBACKUP\tSTATUS\tNOTE")
		for _, it := range out.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", it.Kind, it.Source, it.NewName, it.BackupID, it.Status, it.Reason)
		}
		_ = tw.Flush()
	}); rc != exitOK {
		return rc
	}
	return code
}

func printControlPlaneCopy(out io.Writer, dr apiclient.ControlPlaneDR) {
	c := dr.Copy
	if c == nil {
		return
	}
	state := "ok"
	switch {
	case c.LastError != "":
		state = "failing: " + c.LastError
	case c.Behind:
		state = "behind by " + (time.Duration(c.LagSeconds) * time.Second).String()
	}
	_, _ = fmt.Fprintf(out, "\nControl plane backup copy to %s: %s (last copy %s)\n", orDash(c.TargetName), state, orDash(c.LastAt))
}
