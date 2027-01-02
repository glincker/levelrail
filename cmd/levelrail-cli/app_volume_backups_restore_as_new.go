package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/spec"
)

// Creates a new standalone volume and never touches the live one, so no --confirm gate is needed.
func runAppVolumeBackupsRestoreAsNew(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "app-volume-backups restore-as-new", "print the started clone-restore attempt as JSON to stdout and nothing else", stderr)
	var backupID, newVolumeName string
	fs.StringVar(&backupID, "backup", "", "id of a previously succeeded backup to restore from (required)")
	fs.StringVar(&newVolumeName, "new-volume-name", "", "name for the brand-new, standalone Docker volume, must start with app-<app>- (default: a generated name, see the started attempt's own new_volume_name)")
	fs.StringVar(&newVolumeName, "new-volume", "", "alias of --new-volume-name (same flag as in \"backups volumes restore\")")
	var switchApp, yes, yamlChecked bool
	fs.BoolVar(&switchApp, "switch", false, "once the restore succeeds, mount the new volume in the app in place of the old one and restart it (implies --wait; the old volume is kept)")
	fs.BoolVar(&yes, "yes", false, "with --switch, do not ask before starting")
	fs.BoolVar(&yamlChecked, "app-yaml-checked", false, "with --switch, confirm that no app.yaml will mount the old volume again on a later deploy")
	waitP, timeoutP := opWaitFlags(fs, "restore")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appVolumeBackupsRestoreAsNewUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, ok := requireArgs(fs, stderr, prog, "app-volume-backups restore-as-new", "an app name and a volume name", 2)
	if !ok {
		return exitUsage
	}
	name, volume := rest[0], rest[1]

	if backupID == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--backup is required"))
	}

	waitLimit, err := opWaitLimit(waitP, timeoutP)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if switchApp {
		if waitLimit, err = parseOpTimeout(*timeoutP); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		return restoreAndSwitchVolume(client, volumeSwitchOptions{
			prog: prog, app: name, volume: volume, backupID: backupID, newName: newVolumeName, yes: yes, yamlChecked: yamlChecked, timeout: waitLimit,
		}, stdout, stderr, jsonOut, of)
	}

	started, err := client.TriggerVolumeCloneRestore(context.Background(), name, volume, triggerVolumeCloneRestoreRequest{
		BackupID:      backupID,
		NewVolumeName: newVolumeName,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore %s/%s as new volume: %w", name, volume, err))
	}
	if waitLimit > 0 {
		return finishListedWait(stdout, stderr, jsonOut, of, "clone-restore", started, waitLimit,
			func(r apiclient.VolumeCloneRestoreResource) listedAttempt {
				return listedAttempt{r.ID, r.Status, r.Error}
			},
			func(ctx context.Context) ([]apiclient.VolumeCloneRestoreResource, error) {
				return client.ListVolumeCloneRestores(ctx, name, volume)
			}, waitNext{
				history: fmt.Sprintf("%s app-volume-backups clone-restores %s %s", prog, name, volume),
				retry:   fmt.Sprintf("%s app-volume-backups restore-as-new %s %s --backup %s", prog, name, volume, backupID),
			})
	}

	return writeResult(stdout, stderr, of, started, func() {
		_, _ = fmt.Fprintf(stdout, "clone-restore %q of %s/%s from backup %q into new volume %q started\n", started.ID, name, volume, backupID, started.NewVolumeName)
	})
}

func appVolumeBackupsRestoreAsNewUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s app-volume-backups restore-as-new <app> <volume> --backup ID [--new-volume-name|--new-volume NAME] [--switch [--yes --app-yaml-checked]] [flags]

Creates a brand-new, standalone Docker volume (not attached to any app)
and restores a previously succeeded backup of <app>'s <volume> into it.
Never touches <app>/<volume>'s own live contents: the safe alternative to
"app-volume-backups restore" for inspecting a backup's contents without
risking the original.

With --switch the app then mounts the restored volume at the same path and
restarts, and the command waits until it runs on it. If it does not start, the
old volume and its backup schedule are put back. Otherwise the old volume is
kept, its backup schedule is copied to the new volume and paused on the old
one, and the commands to go back are printed. Retention buckets and hooks are
not copied, and a schedule that was already paused stays paused on the new
volume. The exit code is not 0 when the schedule could not be copied or the
mounts could not be checked. Ctrl-C during the switch puts the old volume back.
An app with other saved changes is refused until they are applied. A later deploy of an app.yaml that declares the
old volume mounts it again and leaves its schedule paused, so rename it there
first. Not for stopped apps, apps that run to completion, services of a compose or managed stack, per-node
services or apps with replicas on other servers.

Flags:
  --backup string             id of a previously succeeded backup to restore from (required)
  --new-volume-name string   name for the new Docker volume, must start with app-<app>-
                              (default: a generated name)
  --new-volume string        alias of --new-volume-name
  --switch                 use the restored volume in the app once the restore succeeds (implies --wait)
  --yes                    with --switch, do not ask before starting
  --app-yaml-checked       with --switch, confirm that no app.yaml will mount the old volume again on a later deploy
  --wait                   block until it finishes; exit 0 succeeded, 5 failed, 6 timed out
  --timeout string         with --wait, give up and exit 6 after this long (default 5m)
  --token string               API token (default: %[2]s env var, then the credentials file)
  --api-url string            control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string            named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                        print the started clone-restore attempt as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// volumeSwitchTimeout bounds the calls that move the app, so a stuck server cannot hang the command.
const volumeSwitchTimeout = 2 * time.Minute

var (
	volumeLogicalNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	// restoredSuffixRe is the suffix mountableVolumeName adds, dropped so a second restore does not stack them.
	restoredSuffixRe = regexp.MustCompile(`-r[0-9a-f]{6}$`)
	// replicaSuffixRe is what a container name has after its release's name, for every replica but the first.
	replicaSuffixRe = regexp.MustCompile(`-r[1-9][0-9]*$`)
)

type volumeSwitchOptions struct {
	prog, app, volume, backupID, newName string
	yes, yamlChecked                     bool
	timeout                              time.Duration
}

// volumeSwitchPlan is what the user confirms; the app must still match it after the restore.
type volumeSwitchPlan struct {
	app, from, to, path, nodeID string
	before                      []appVolumeResource
	// schedulePaused says from has a schedule that is paused, so the copy on to is paused too.
	schedulePaused bool
}

type volumeSwitchResult struct {
	Restore  volumeCloneRestoreResource `json:"restore"`
	Switched bool                       `json:"switched"`
	// Verified is false when the server could not show what the containers mount.
	Verified      bool     `json:"verified"`
	OldVolume     string   `json:"old_volume"`
	NewVolume     string   `json:"new_volume"`
	ContainerPath string   `json:"container_path"`
	Warnings      []string `json:"warnings,omitempty"`
	GoBack        []string `json:"go_back"`
	// schedulePaused says the old volume's schedule was running before the switch.
	schedulePaused bool
	// scheduleCopied says the new volume has a full copy of the schedule.
	scheduleCopied bool
	// incomplete makes the exit code not 0 although the app was switched.
	incomplete bool
}

// switchRolloutError is an app that did not come up on the restored volume.
type switchRolloutError struct {
	code int
	msg  string
}

func (e *switchRolloutError) Error() string { return e.msg }

func appVolumePrefix(app string) string { return "app-" + app + "-" }

// mountableVolumeName is a new Docker volume name the app can mount: the server
// only ever mounts "app-<app>-<name>", never the default "clone-" name.
func mountableVolumeName(app, volume string) (string, error) {
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate volume name: %w", err)
	}
	return appVolumePrefix(app) + restoredSuffixRe.ReplaceAllString(volume, "") + "-r" + hex.EncodeToString(b), nil
}

func (p volumeSwitchPlan) after() []appVolumeResource {
	out := slices.Clone(p.before)
	for i := range out {
		if out[i].Name == p.from {
			out[i].Name = p.to
		}
	}
	return out
}

// refuseVolumeSwitch names what makes a one-server swap and restart unsafe for app.
func refuseVolumeSwitch(app apiclient.AppResource) error {
	switch {
	case app.ManagedByStack != "":
		return newValidationError("app %q is managed by stack %q: change the volume in its stack file, --switch cannot", app.Name, app.ManagedByStack)
	case app.Workload == "per-node" || slices.ContainsFunc(app.ReplicaNodes, func(n string) bool { return n != app.NodeID }):
		return newValidationError("app %q runs on several servers and the restored volume is only on one, so --switch cannot change it", app.Name)
	case app.Health != nil && spec.IsRunToCompletionRestart(app.Health.Restart):
		return newValidationError("app %q runs to completion (restart: %s), so switching would run its job again and --switch cannot tell that it runs on the restored volume", app.Name, app.Health.Restart)
	case app.Suspended:
		return newValidationError("app %q is stopped, so it cannot be restarted on the restored volume: start it first", app.Name)
	}
	return nil
}

func planVolumeSwitch(ctx context.Context, client *Client, o volumeSwitchOptions) (volumeSwitchPlan, error) {
	app, err := client.GetApp(ctx, o.app)
	if err != nil {
		return volumeSwitchPlan{}, fmt.Errorf("get app %q: %w", o.app, err)
	}
	if err := refuseVolumeSwitch(app); err != nil {
		return volumeSwitchPlan{}, err
	}
	to, ok := strings.CutPrefix(o.newName, appVolumePrefix(o.app))
	if !ok || !volumeLogicalNameRe.MatchString(to) {
		return volumeSwitchPlan{}, newValidationError("app %q cannot mount a volume named %q: with --switch the name must be %q plus lowercase letters, numbers and hyphens, or leave --new-volume-name out", o.app, o.newName, appVolumePrefix(o.app))
	}
	plan := volumeSwitchPlan{app: o.app, from: o.volume, to: to, nodeID: app.NodeID, before: app.Volumes}
	for _, v := range app.Volumes {
		if v.Name == to {
			return volumeSwitchPlan{}, newValidationError("app %q already uses volume %q: choose another name", o.app, to)
		}
		if v.Name == o.volume {
			plan.path = v.ContainerPath
		}
	}
	if plan.path == "" {
		return volumeSwitchPlan{}, newValidationError("volume %q not found on app %q", o.volume, o.app)
	}
	stack, err := composeStackOf(ctx, client, o.app)
	if err != nil {
		return volumeSwitchPlan{}, err
	}
	if stack != "" {
		return volumeSwitchPlan{}, newValidationError("app %q is a service of compose stack %q: its compose file decides the volume, so --switch cannot change it", o.app, stack)
	}
	if err := refusePendingChanges(ctx, client, o.app); err != nil {
		return volumeSwitchPlan{}, err
	}
	schedule, err := client.GetVolumeBackupSchedule(ctx, o.app, o.volume)
	if err != nil {
		return volumeSwitchPlan{}, fmt.Errorf("read the backup schedule of %q: %w", o.volume, err)
	}
	plan.schedulePaused = schedule.Schedule != "" && schedule.Paused
	return plan, nil
}

// refusePendingChanges keeps the restart that applies other changes from also
// mounting the new volume, which would make a refused switch impossible to undo safely.
func refusePendingChanges(ctx context.Context, client *Client, app string) error {
	pending, err := client.GetPendingChanges(ctx, app)
	if err != nil {
		return fmt.Errorf("check app %q for other saved changes: %w", app, err)
	}
	if pending.Pending {
		return newValidationError("app %q has saved changes that are not applied yet (%s), so its volume was not changed: apply them with \"apps apply %s\" and wait until it runs, then switch", app, describePendingChanges(pending), app)
	}
	return nil
}

// composeStackOf names the compose stack that owns the app. A service is called
// "<stack>-<key>", so only the app's own name prefixes can be its stack.
func composeStackOf(ctx context.Context, client *Client, app string) (string, error) {
	for candidate := app; candidate != ""; {
		stack, err := client.GetComposeStack(ctx, candidate)
		var apiErr *apiclient.APIError
		switch {
		case err == nil:
			// The server answers for a plain app too: itself as the only service, with no revision.
			if stack.Revision == 0 && candidate == app {
				break
			}
			for _, s := range stack.Services {
				if s.Name == app {
					return candidate, nil
				}
			}
		case errors.As(err, &apiErr) && slices.Contains([]int{http.StatusNotFound, http.StatusNotImplemented}, apiErr.StatusCode):
			// Not a stack.
		default:
			return "", fmt.Errorf("check whether app %q belongs to a compose stack: %w", app, err)
		}
		candidate = candidate[:max(strings.LastIndex(candidate, "-"), 0)]
	}
	return "", nil
}

func restoreAndSwitchVolume(client *Client, o volumeSwitchOptions, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	ctx := context.Background()
	if o.newName == "" {
		name, err := mountableVolumeName(o.app, o.volume)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		o.newName = name
	}
	plan, err := planVolumeSwitch(ctx, client, o)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	_, _ = fmt.Fprintf(stderr, `restore backup %q into new volume %q, then on app %q:
  %s: volume %q -> %q
  the app restarts; anything written to %q since the backup is not in the new volume
  %q is kept, not deleted
  its backup schedule is copied to %q and paused on %q; retention buckets and hooks are not copied
  warning: a later deploy of an app.yaml that declares %q mounts the old volume again and leaves its
  backup schedule paused: rename it to %q there first
`, o.backupID, o.newName, o.app, plan.path, plan.from, plan.to, plan.from, plan.from, plan.to, plan.from, plan.from, plan.to)
	if plan.schedulePaused {
		_, _ = fmt.Fprintf(stderr, "  warning: %s\n", pausedCopyWarning(o.prog, plan))
	}
	if err := confirmAction(os.Stdin, stderr, fmt.Sprintf("restore and switch app %q to the restored volume", o.app), o.yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := confirmAction(os.Stdin, stderr, fmt.Sprintf("no app.yaml still declares %q for app %q", plan.from, o.app), o.yamlChecked, "--app-yaml-checked"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	// From here on Ctrl-C must not leave the app halfway between the volumes.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	// restore-to, unlike restore-as-new, refuses a volume name that already exists.
	accepted, err := client.RestoreVolumeTo(ctx, o.app, o.volume, apiclient.VolumeRestoreToRequest{BackupID: o.backupID, NewVolumeName: o.newName})
	if err != nil {
		return interruptedOr(ctx, reportError(stdout, stderr, jsonOut, fmt.Errorf("restore %s/%s as new volume: %w", o.app, o.volume, err)))
	}
	final, code, err := waitForOperation(ctx, o.timeout, opWaitPollInterval,
		volumeCloneRestoreResource{ID: accepted.ID, NewVolumeName: accepted.NewVolumeName, BackupHistoryID: o.backupID, Status: "running"},
		func(r volumeCloneRestoreResource) string { return r.Status },
		func(ctx context.Context) (volumeCloneRestoreResource, bool, error) {
			rows, err := client.ListVolumeCloneRestores(ctx, o.app, o.volume)
			for _, r := range rows {
				if r.ID == accepted.ID {
					return r, true, nil
				}
			}
			return volumeCloneRestoreResource{}, false, err
		})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for clone-restore %q (app %q was not changed): %w", accepted.ID, o.app, err))
	}
	result := volumeSwitchResult{Restore: final, OldVolume: plan.from, NewVolume: plan.to, ContainerPath: plan.path, GoBack: []string{}}
	if code != exitOK {
		status := waitedStatus(final.Status, code)
		if code = interruptedOr(ctx, code); code == exitInterrupted {
			status = "interrupted, the restore itself continues on the server"
		}
		if printed := writeResult(stdout, stderr, of, result, func() {
			_, _ = fmt.Fprintf(stdout, "clone-restore %q: %s\n", final.ID, status)
			if final.Error != "" {
				_, _ = fmt.Fprintf(stdout, "  %s\n", final.Error)
			}
			_, _ = fmt.Fprintf(stdout, "app %q was not changed and still uses %q\n", o.app, plan.from)
			printWaitNext(stdout, code, waitNext{
				history: fmt.Sprintf("%s app-volume-backups clone-restores %s %s", o.prog, o.app, o.volume),
				retry:   fmt.Sprintf("%s app-volume-backups restore-as-new %s %s --backup %s --switch", o.prog, o.app, o.volume, o.backupID),
			})
		}); printed != exitOK {
			return printed
		}
		return code
	}

	_, _ = fmt.Fprintf(stderr, "switching app %q to %q; Ctrl-C puts %q back first, so let it finish\n", plan.app, plan.to, plan.from)
	if err := switchAppVolume(ctx, client, plan, accepted.NodeID, o.timeout, &result); err != nil {
		// Flattened: the hint for an API or network error would replace how the app was left.
		reportError(stdout, stderr, jsonOut, errors.New("backup is restored in volume \""+o.newName+"\", but the switch did not finish: "+err.Error()))
		if rollout := (*switchRolloutError)(nil); errors.As(err, &rollout) {
			return rollout.code
		}
		return interruptedOr(ctx, exitCodeForError(err))
	}
	if result.scheduleCopied && !result.schedulePaused {
		result.Warnings = append(result.Warnings, pausedCopyWarning(o.prog, plan))
	}
	// A schedule is only reachable while its volume is attached. The restart is
	// explicit because the server may not see a volume change as pending.
	if result.schedulePaused && result.scheduleCopied {
		result.GoBack = append(result.GoBack, fmt.Sprintf("%s app-volume-backups schedule pause %s %s", o.prog, plan.app, plan.to))
	}
	result.GoBack = append(result.GoBack,
		fmt.Sprintf("%s apps volumes detach %s --name %s", o.prog, plan.app, plan.to),
		fmt.Sprintf("%s apps volumes attach %s --name %s --path %s", o.prog, plan.app, plan.from, plan.path),
		fmt.Sprintf("%s apps restart %s", o.prog, plan.app))
	if result.schedulePaused {
		result.GoBack = append(result.GoBack, fmt.Sprintf("%s app-volume-backups schedule resume %s %s", o.prog, plan.app, plan.from))
	}
	printed := writeResult(stdout, stderr, of, result, func() {
		if result.Verified {
			_, _ = fmt.Fprintf(stdout, "app %q now runs on %q at %s\n", plan.app, plan.to, plan.path)
		} else {
			_, _ = fmt.Fprintf(stdout, "app %q was set to %q at %s and restarted\n", plan.app, plan.to, plan.path)
		}
		for _, w := range result.Warnings {
			_, _ = fmt.Fprintf(stdout, "warning: %s\n", w)
		}
		_, _ = fmt.Fprintf(stdout, "%q is kept. To go back, first check that Docker volume %q still exists (a missing one starts the app on an empty volume), then:\n  %s\n", plan.from, appVolumePrefix(plan.app)+plan.from, strings.Join(result.GoBack, "\n  "))
	})
	if printed == exitOK && result.incomplete {
		return exitAPIError
	}
	return printed
}

// interruptedOr is the Ctrl-C exit code once ctx was interrupted, else code.
func interruptedOr(ctx context.Context, code int) int {
	if ctx.Err() != nil {
		return exitInterrupted
	}
	return code
}

func pausedCopyWarning(prog string, plan volumeSwitchPlan) string {
	return fmt.Sprintf("the backup schedule of %q is paused, so backups of %q are paused too; after the switch resume them with: %s app-volume-backups schedule resume %s %s", plan.from, plan.to, prog, plan.app, plan.to)
}

// checkUnchanged refuses when app no longer matches what the user confirmed.
func checkUnchanged(ctx context.Context, client *Client, plan volumeSwitchPlan, restoredNode string) (apiclient.AppResource, error) {
	app, err := client.GetApp(ctx, plan.app)
	if err != nil {
		return app, fmt.Errorf("get app %q: %w", plan.app, err)
	}
	if err := refuseVolumeSwitch(app); err != nil {
		return app, err
	}
	if app.NodeID != plan.nodeID || app.NodeID != restoredNode {
		return app, newValidationError("app %q is on another server than the restored volume, so it was not changed", plan.app)
	}
	if !slices.Equal(app.Volumes, plan.before) {
		return app, newValidationError("the volumes of app %q changed during the restore, so it was not changed", plan.app)
	}
	return app, nil
}

// switchAppVolume mounts plan.to in place of plan.from, restarts the app and
// waits until it runs on it. It refuses when the app no longer matches the plan;
// any later failure puts the old volume and its backup schedule back.
func switchAppVolume(ctx context.Context, client *Client, plan volumeSwitchPlan, restoredNode string, rolloutTimeout time.Duration, result *volumeSwitchResult) error {
	sctx, cancel := context.WithTimeout(ctx, volumeSwitchTimeout)
	defer cancel()
	app, err := checkUnchanged(sctx, client, plan, restoredNode)
	if err != nil {
		return err
	}
	if err := refusePendingChanges(sctx, client, plan.app); err != nil {
		return err
	}
	// Only this route refuses a protected environment. It runs before the swap, so a refusal changes nothing.
	if _, err := client.ApplyPendingChanges(sctx, plan.app); err != nil {
		return fmt.Errorf("app %q cannot be restarted now, so its volume was not changed: %w", plan.app, err)
	}
	prior, err := latestDeployID(sctx, client, plan.app)
	if err != nil {
		return err
	}
	schedule, err := client.GetVolumeBackupSchedule(sctx, plan.app, plan.from)
	if err != nil {
		return fmt.Errorf("read the backup schedule of %q: %w", plan.from, err)
	}
	active := schedule.Schedule != "" && !schedule.Paused

	undo := func(cause error, restart bool) error {
		// The failure may be that ctx ended, so putting things back gets its own time.
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), volumeSwitchTimeout)
		defer cancel()
		return undoVolumeSwitch(uctx, client, plan, cause, restart, active)
	}
	unpause := func(cause error) error {
		if !active {
			return cause
		}
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), volumeSwitchTimeout)
		defer cancel()
		return resumeOldSchedule(uctx, client, plan, cause)
	}
	// The schedule of a detached volume cannot be reached and would fail every run, so pause it first.
	if active {
		if _, err := client.PauseVolumeBackupSchedule(sctx, plan.app, plan.from, true); err != nil {
			return unpause(fmt.Errorf("pause the backup schedule of %q: %w", plan.from, err))
		}
	}
	// The write replaces the whole list, so look again right before it.
	if _, err := checkUnchanged(sctx, client, plan, restoredNode); err != nil {
		return unpause(err)
	}
	if _, err := client.SetAppVolumes(sctx, plan.app, setAppVolumesRequest{Volumes: plan.after()}); err != nil {
		return undo(fmt.Errorf("mount %q in app %q: %w", plan.to, plan.app, err), false)
	}
	if _, err := client.RestartApp(sctx, plan.app); err != nil {
		return undo(fmt.Errorf("restart app %q: %w", plan.app, err), !refusedByServer(err))
	}
	verified, err := waitVolumeRollout(ctx, client, plan, volumeRolloutStart{prior, app.PreviousReleaseHeldUntil}, rolloutTimeout)
	if err != nil {
		return undo(err, true)
	}
	result.Switched, result.Verified, result.schedulePaused = true, verified, active
	if !verified {
		result.incomplete = true
		result.Warnings = append(result.Warnings, fmt.Sprintf("the server could not show which volume the containers of app %q mount, so check by hand that it runs on %q", plan.app, plan.to))
	}

	if schedule.Schedule == "" {
		return nil
	}
	cctx, cancelCopy := context.WithTimeout(context.WithoutCancel(ctx), volumeSwitchTimeout)
	defer cancelCopy()
	if err := copyVolumeSchedule(cctx, client, plan, schedule); err != nil {
		result.incomplete = true
		result.Warnings = append(result.Warnings, fmt.Sprintf("the backup schedule of %q is paused and was not fully copied to %q, so check or set the schedule of %q by hand: %v", plan.from, plan.to, plan.to, err))
		return nil
	}
	result.scheduleCopied = true
	return nil
}

// refusedByServer reports an answer that rules out the request took effect.
// Any other error is ambiguous.
func refusedByServer(err error) bool {
	var apiErr *apiclient.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 && apiErr.StatusCode != http.StatusRequestTimeout
}

// undoVolumeSwitch puts the old volume and its schedule back after cause. restart
// is set when a container may already run on the new volume.
func undoVolumeSwitch(ctx context.Context, client *Client, plan volumeSwitchPlan, cause error, restart, scheduleWasActive bool) error {
	if err := putVolumeBack(ctx, client, plan); err != nil {
		left := fmt.Sprintf("app %q may still be set to %q, which its next restart mounts", plan.app, plan.to)
		if scheduleWasActive {
			left += fmt.Sprintf(", and the backup schedule of %q is paused", plan.from)
		}
		return errors.Join(cause, fmt.Errorf("%s: %w", left, err))
	}
	out := fmt.Errorf("%w (the app was set back to %q)", cause, plan.from)
	if restart {
		if _, err := client.RestartApp(ctx, plan.app); err != nil {
			out = errors.Join(out, fmt.Errorf("app %q may still run on %q until you restart it: %w", plan.app, plan.to, err))
		}
	}
	if scheduleWasActive {
		return resumeOldSchedule(ctx, client, plan, out)
	}
	return out
}

// resumeOldSchedule starts the old volume's schedule again and returns cause, plus what to do when that fails.
func resumeOldSchedule(ctx context.Context, client *Client, plan volumeSwitchPlan, cause error) error {
	if _, err := client.PauseVolumeBackupSchedule(ctx, plan.app, plan.from, false); err != nil {
		return errors.Join(cause, fmt.Errorf("the backup schedule of %q is still paused, resume it with \"app-volume-backups schedule resume %s %s\": %w", plan.from, plan.app, plan.from, err))
	}
	return cause
}

// putVolumeBack renames only the switched entry, so a volume edit made meanwhile is kept.
func putVolumeBack(ctx context.Context, client *Client, plan volumeSwitchPlan) error {
	app, err := client.GetApp(ctx, plan.app)
	if err != nil {
		return fmt.Errorf("get app %q: %w", plan.app, err)
	}
	volumes := slices.Clone(app.Volumes)
	i := slices.IndexFunc(volumes, func(v appVolumeResource) bool { return v.Name == plan.to })
	if i < 0 {
		if slices.ContainsFunc(volumes, func(v appVolumeResource) bool { return v.Name == plan.from }) {
			return nil
		}
		return fmt.Errorf("its volumes were changed meanwhile and %q is not among them", plan.from)
	}
	volumes[i].Name = plan.from
	_, err = client.SetAppVolumes(ctx, plan.app, setAppVolumesRequest{Volumes: volumes})
	return err
}

// latestDeployID is "" for an app that was never deployed.
func latestDeployID(ctx context.Context, client *Client, app string) (string, error) {
	d, err := client.GetDeploy(ctx, app, "latest")
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the latest deploy of app %q: %w", app, err)
	}
	return d.ID, nil
}

// volumeRolloutStart is what the server reported before the restart.
type volumeRolloutStart struct {
	deployID, heldUntil string
}

// waitVolumeRollout blocks until the restart serves, a ready container mounts plan.to and
// none still serves on plan.from. verified is false when the server cannot show the mounts.
func waitVolumeRollout(parent context.Context, client *Client, plan volumeSwitchPlan, start volumeRolloutStart, timeout time.Duration) (verified bool, err error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	ended := func() error {
		if parent.Err() != nil {
			return &switchRolloutError{exitInterrupted, fmt.Sprintf("interrupted before app %q ran on %q", plan.app, plan.to)}
		}
		return &switchRolloutError{exitDeployTimeout, fmt.Sprintf("app %q did not run only on %q within %s", plan.app, plan.to, timeout)}
	}
	id, err := latestDeployID(ctx, client, plan.app)
	if err != nil {
		if ctx.Err() != nil {
			return false, ended()
		}
		return false, err
	}
	if id == start.deployID {
		return false, &switchRolloutError{exitDeployFailed, fmt.Sprintf("the server recorded no restart of app %q, so it is unknown whether it runs on %q", plan.app, plan.to)}
	}
	res, err := client.WaitForDeploy(ctx, plan.app, id, apiclient.WaitOptions{Interval: opWaitPollInterval})
	switch {
	case ctx.Err() != nil:
		return false, ended()
	case err != nil:
		return false, err
	case res.Deploy.Outcome != apiclient.DeployOutcomeHealthy:
		return false, &switchRolloutError{exitDeployFailed, fmt.Sprintf("app %q did not start on %q: %s %s", plan.app, plan.to, res.Deploy.Outcome, res.Deploy.OutcomeReason)}
	}
	last := mountsWaiting
	for {
		seen := lookAtMounts(ctx, client, plan, start.heldUntil)
		if (seen == mountsMoved || seen == mountsHidden) && !appReady(ctx, client, plan.app) {
			seen = mountsWaiting
		}
		switch {
		case ctx.Err() != nil:
		case seen == mountsMoved:
			return true, nil
		case seen == mountsHidden:
			return false, nil
		default:
			last = seen
		}
		select {
		case <-ctx.Done():
			// The deploy is healthy and nothing contradicts it, the mounts just could not be read.
			if parent.Err() == nil && last == mountsUnreadable {
				return false, nil
			}
			return false, ended()
		case <-time.After(opWaitPollInterval):
		}
	}
}

type mountsSeen int

const (
	mountsWaiting    mountsSeen = iota // not on the new volume yet, or still on the old one
	mountsMoved                        // only the new volume serves
	mountsUnreadable                   // this look failed, another one may work
	mountsHidden                       // this server never shows live mounts
)

// lookAtMounts checks the live mounts, because a restart keeps the image and an older pass can
// report it as serving. heldBefore is the hold on the previous release before the restart.
func lookAtMounts(ctx context.Context, client *Client, plan volumeSwitchPlan, heldBefore string) mountsSeen {
	containers, err := client.ListAppContainers(ctx, plan.app)
	if err != nil {
		if refusedByServer(err) || isNotImplemented(err) {
			return mountsHidden
		}
		return mountsUnreadable
	}
	mounts := func(c apiclient.AppContainer, volume string) bool {
		return slices.ContainsFunc(c.Mounts, func(m apiclient.AppContainerMount) bool {
			return m.Source == appVolumePrefix(plan.app)+volume && m.Target == plan.path
		})
	}
	ready, onOld := false, false
	releases := map[string]bool{}
	for _, c := range containers {
		switch {
		case c.State != "running":
		case slices.Contains(c.Unavailable, "live_inspect"):
			return mountsUnreadable
		case slices.Contains(c.Unavailable, "health"):
			// Without a live inspect, mounts are only what the app declares.
			return mountsHidden
		default:
			releases[replicaSuffixRe.ReplaceAllString(c.Name, "")] = true
		}
	}
	for _, c := range containers {
		switch {
		case c.State != "running":
		case mounts(c, plan.from):
			onOld = true
		case mounts(c, plan.to):
			if c.Health != nil && !slices.Contains([]string{"", "none", "healthy"}, c.Health.Status) {
				return mountsWaiting
			}
			ready = true
		}
	}
	if !ready || onOld && !previousHeld(ctx, client, plan.app, heldBefore, len(releases)) {
		return mountsWaiting
	}
	return mountsMoved
}

// previousHeld reports whether the server keeps the release this restart replaced as a
// rollback target. It gets no traffic, so it may stay on the old volume. A Next.js grace
// window can leave the time unchanged; then only the new and the held release may run.
func previousHeld(ctx context.Context, client *Client, app, heldBefore string, releases int) bool {
	res, err := client.GetApp(ctx, app)
	if err != nil || res.PreviousReleaseHeldUntil == heldBefore && releases != 2 {
		return false
	}
	until, err := time.Parse(time.RFC3339, res.PreviousReleaseHeldUntil)
	return err == nil && until.After(time.Now())
}

// appReady reads the current Ready condition; a server that reports none is trusted.
func appReady(ctx context.Context, client *Client, app string) bool {
	status, err := client.GetAppStatus(ctx, app)
	if err != nil {
		return refusedByServer(err) || isNotImplemented(err)
	}
	return !slices.ContainsFunc(status.Conditions, func(c apiclient.ConditionResource) bool {
		return c.Type == "Ready" && c.Status != "True"
	})
}

func isNotImplemented(err error) bool {
	var apiErr *apiclient.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotImplemented
}

func copyVolumeSchedule(ctx context.Context, client *Client, plan volumeSwitchPlan, s apiclient.VolumeBackupScheduleResource) error {
	req := apiclient.SetVolumeBackupScheduleRequest{TargetID: s.TargetID, Schedule: s.Schedule, Retain: s.Retain, RetainDays: s.RetainDays, SqlitePath: s.SqlitePath}
	if s.Continuous {
		req.Continuous = &s.Continuous
	}
	if _, err := client.SetVolumeBackupSchedule(ctx, plan.app, plan.to, req); err != nil {
		return err
	}
	if s.Paused {
		_, err := client.PauseVolumeBackupSchedule(ctx, plan.app, plan.to, true)
		return err
	}
	return nil
}
