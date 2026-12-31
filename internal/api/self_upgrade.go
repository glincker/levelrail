package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
	"github.com/glincker/levelrail/kit/semver"
	"github.com/glincker/levelrail/kit/upgrade"
)

const (
	selfUpgradeNotesLimit = 50
	selfUpgradeListLimit  = 50
	selfUpgradeNotesTTL   = 10 * time.Minute
	maxAckIDs             = 64
)

// SelfUpgradeStore is what the self-upgrade routes persist and read.
type SelfUpgradeStore interface {
	UpsertSelfUpgradeAttempt(ctx context.Context, a store.SelfUpgradeAttempt) error
	ListSelfUpgradeAttempts(ctx context.Context, limit int) ([]store.SelfUpgradeAttempt, error)
}

// SelfUpgradeLauncher starts the host command. Tests replace it.
type SelfUpgradeLauncher func(ctx context.Context, args []string) error

type selfUpgradeConfig struct {
	store    SelfUpgradeStore
	launch   SelfUpgradeLauncher
	rollback SelfUpgradeLauncher
	restore  SelfUpgradeLauncher
	notes    func(ctx context.Context) ([]upgrade.HistoryRelease, error)
	// discover finds the newest tag without the releases API; nil disables the fallback.
	discover  func(ctx context.Context) (*githubRelease, error)
	canLaunch func() (bool, string)
	// container is set when this server runs as a container and upgrades by replacing it.
	container ContainerUpgrader
	mu        sync.Mutex
	cached    []upgrade.HistoryRelease
	cachedAt  time.Time
}

// WithSelfUpgrade enables the self-upgrade plan, start and attempts routes.
// launch may be nil to use systemd-run on a root host.
func WithSelfUpgrade(s SelfUpgradeStore, launch SelfUpgradeLauncher) Option {
	return func(rt *Router) {
		c := &selfUpgradeConfig{store: s, launch: launch}
		c.notes = func(ctx context.Context) ([]upgrade.HistoryRelease, error) {
			return upgrade.FetchHistory(ctx, githubRepo, "all", selfUpgradeNotesLimit)
		}
		c.discover = rt.discoverForChannel
		c.canLaunch = hostCanLaunch
		if launch == nil {
			c.launch = systemdRunLauncher
		}
		c.rollback = func(ctx context.Context, args []string) error { return launchHostCommand(ctx, "rollback", args) }
		c.restore = func(ctx context.Context, args []string) error { return launchHostCommand(ctx, "restore-point", args) }
		if launch != nil {
			c.rollback = launch
			c.restore = launch
		}
		rt.selfUpgrade = c
	}
}

// ContainerUpgrader replaces the container this server runs in. Launch takes
// the same flags as the host command; the release tag alone picks the image.
type ContainerUpgrader interface {
	Supported() (ok bool, reason string)
	// PinnedImage is the image reference when it names one release, or "".
	PinnedImage() string
	Disk() selfupgrade.DiskReport
	// Install says how this container was started and what stops an upgrade.
	Install() InstallInfo
	Launch(ctx context.Context, args []string) error
}

const (
	containerUpgradeCLI = "levelrail-cli upgrade --apply"
	// containerNoRestore explains why old releases are not one click in a container.
	containerNoRestore = "this server runs as a container, which keeps no earlier release to switch back to; a failed upgrade still rolls back by itself"
)

const (
	reasonNotRoot      = "the control plane does not run as root on this host"
	reasonNoSystemd    = "systemd is not the init system on this host"
	reasonNoSystemdRun = "systemd-run is not installed"
)

var errContainerNoRestore = errors.New(containerNoRestore)

// WithContainerSelfUpgrade makes the self-upgrade routes replace the server's
// own container. Pass it after WithSelfUpgrade.
func WithContainerSelfUpgrade(u ContainerUpgrader) Option {
	return func(rt *Router) {
		if rt.selfUpgrade == nil {
			return
		}
		no := func(context.Context, []string) error { return errContainerNoRestore }
		c := rt.selfUpgrade
		c.container, c.canLaunch, c.launch, c.rollback, c.restore = u, u.Supported, u.Launch, no, no
	}
}

// autoHold says why this install takes no automatic upgrades, or "".
func (c *selfUpgradeConfig) autoHold() string {
	if c.container == nil {
		return ""
	}
	if ref := c.container.PinnedImage(); ref != "" {
		return "this container is pinned to " + ref + ", so automatic upgrades leave it alone; upgrade it yourself or use a moving tag such as latest"
	}
	return ""
}

// canRestore is canLaunch for going back to an earlier release.
func (c *selfUpgradeConfig) canRestore() (bool, string) {
	if c.container != nil {
		return false, containerNoRestore
	}
	return c.canLaunch()
}

func hostCanLaunch() (bool, string) {
	if os.Geteuid() != 0 {
		return false, reasonNotRoot
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return false, reasonNoSystemd
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		return false, reasonNoSystemdRun
	}
	return true, ""
}

// hostEnvPassthrough are the non-secret variables the host command needs to
// find the same brand file, data directory and listen address as the service.
var hostEnvPassthrough = []string{
	"APP_DATA_DIR", "APP_BRAND_FILE", "APP_HTTP_ADDR", "APP_INSTALL_VERIFY",
	"APP_UPGRADE_RESTORE_POINTS", "APP_UPGRADE_RESTORE_POINTS_MAX_MB", "APP_UPGRADE_VERIFY_WINDOW",
	"LEVELRAIL_RELEASE_BASE_URL", "LEVELRAIL_INSECURE_MIRROR",
	selfupgrade.EnvDownloadStall, selfupgrade.EnvDownloadDeadline, selfupgrade.EnvHeartbeat, selfupgrade.EnvOrphanAfter,
	selfupgrade.EnvRollbackFloor, selfupgrade.EnvCheckAttempts, selfupgrade.EnvCheckRetry, selfupgrade.EnvMigrateCheck,
	"APP_AGENT_ADDR", "APP_MASTER_KEY_FILE",
}

// systemdRunArgs builds the systemd-run argv. A transient unit starts with an
// empty environment and cwd "/", so without the working directory and the
// passthrough variables the host command cannot find brand.yaml and exits.
func systemdRunArgs(exe, unit, cwd string, getenv func(string) string, args []string) []string {
	return systemdRunArgsFor("self-upgrade", exe, unit, cwd, getenv, args)
}

func systemdRunArgsFor(sub, exe, unit, cwd string, getenv func(string) string, args []string) []string {
	full := []string{"--collect", "--quiet", "--unit=" + unit}
	if cwd != "" {
		full = append(full, "--working-directory="+cwd)
	}
	for _, k := range hostEnvPassthrough {
		if v := getenv(k); v != "" {
			full = append(full, "--setenv="+k+"="+v)
		}
	}
	if getenv("APP_MASTER_KEY") != "" {
		full = append(full, "--setenv="+selfupgrade.EnvMasterKeyInEnv+"=1")
	}
	full = append(full, exe, sub)
	return append(full, args...)
}

func systemdRunLauncher(ctx context.Context, args []string) error {
	return launchHostCommand(ctx, "self-upgrade", args)
}

func launchHostCommand(ctx context.Context, sub string, args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate own executable: %w", err)
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	unit := fmt.Sprintf("%s-%s-%d", filepath.Base(exe), sub, time.Now().Unix())
	cwd, _ := os.Getwd()
	full := systemdRunArgsFor(sub, exe, unit, cwd, os.Getenv, args)
	// A transient unit, so stopping the control plane unit does not kill the
	// upgrade that is replacing it.
	out, err := exec.CommandContext(ctx, "systemd-run", full...).CombinedOutput() //nolint:gosec // fixed program, argv validated by the caller
	if err != nil {
		return fmt.Errorf("systemd-run: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (c *selfUpgradeConfig) releases(ctx context.Context) ([]upgrade.HistoryRelease, error) {
	list, _, err := c.releasesWithSource(ctx)
	return list, err
}

// releasesWithSource also says when the list is only the newest tag learned
// from the public release pages, which carries no release notes.
func (c *selfUpgradeConfig) releasesWithSource(ctx context.Context) ([]upgrade.HistoryRelease, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cached != nil && time.Since(c.cachedAt) < selfUpgradeNotesTTL {
		return c.cached, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, historyFetchTimeout)
	defer cancel()
	list, err := c.notes(ctx)
	if err != nil {
		if c.cached != nil {
			return c.cached, false, nil
		}
		if c.discover != nil {
			if found, derr := c.discover(ctx); derr == nil && found != nil {
				return []upgrade.HistoryRelease{{Tag: found.TagName, URL: found.HTMLURL, PublishedAt: found.PublishedAt}}, true, nil
			}
		}
		return nil, false, err
	}
	c.cached, c.cachedAt = list, time.Now()
	return list, false, nil
}

func (c *selfUpgradeConfig) expire() {
	c.mu.Lock()
	c.cachedAt = time.Time{}
	c.mu.Unlock()
}

type selfUpgradeBreaking struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Summary     string `json:"summary"`
	RequiresAck bool   `json:"requires_ack"`
}

// selfUpgradeSkipped is one release passed over by the upgrade, with its
// own breaking changes so the page can group them per version.
type selfUpgradeSkipped struct {
	Version  string                `json:"version"`
	Notes    string                `json:"notes"`
	Breaking []selfUpgradeBreaking `json:"breaking"`
}

type selfUpgradePlanResource struct {
	// Skipped lists every release newer than the running one up to the target, oldest first.
	Skipped        []selfUpgradeSkipped  `json:"skipped"`
	CurrentVersion string                `json:"current_version"`
	TargetVersion  string                `json:"target_version"`
	Breaking       []selfUpgradeBreaking `json:"breaking"`
	NotesAvailable bool                  `json:"notes_available"`
	// NotesSource is "fallback" when the release was found on the public release pages and has no notes.
	NotesSource    string   `json:"notes_source,omitempty"`
	CanApply       bool     `json:"can_apply"`
	CannotApplyWhy string   `json:"cannot_apply_reason,omitempty"`
	Command        string   `json:"command"`
	Steps          []string `json:"steps"`
	// SignaturePinned is false until a release signature has been verified
	// on this host; until then upgrades accept checksum-only releases.
	SignaturePinned        bool   `json:"signature_pinned"`
	SignaturePinnedVersion string `json:"signature_pinned_version,omitempty"`
	// Edge is set when the channel's target is the edge container image,
	// which this self-upgrade does not apply.
	Edge *edgeGuidance `json:"edge,omitempty"`
	// Schema fields are omitted when the live database or the target manifest is unreadable.
	DBSchemaVersion     *int `json:"db_schema_version,omitempty"`
	TargetSchemaVersion *int `json:"target_schema_version,omitempty"`
	// PendingMigrations is how many migrations the upgrade will run, when known.
	PendingMigrations *int `json:"pending_migrations,omitempty"`
	// PendingMigrationList names them in order; the source says whose list it is.
	PendingMigrationList   []store.PendingMigration `json:"pending_migration_list,omitempty"`
	PendingMigrationSource string                   `json:"pending_migration_source,omitempty"`
	PendingMigrationNote   string                   `json:"pending_migration_note,omitempty"`
	RollbackCommands       []string                 `json:"rollback_commands,omitempty"`
	// Disk, downtime and backup describe what the upgrade touches, so a dry run is a full report.
	Disk            selfupgrade.DiskReport `json:"disk"`
	DowntimeSeconds int                    `json:"downtime_seconds"`
	Restart         string                 `json:"restart_behaviour"`
	Backup          selfUpgradeBackupPlan  `json:"backup"`
}

// selfUpgradeBackupPlan is the pre-upgrade backup the engine takes first.
type selfUpgradeBackupPlan struct {
	WillTake bool `json:"will_take"`
	// VerifyRestore is the upgrade.verify_backup setting: the backup is restored to a scratch copy and checked first.
	VerifyRestore  bool   `json:"verify_restore"`
	Dir            string `json:"dir,omitempty"`
	RestoreCommand string `json:"restore_command,omitempty"`
}

const (
	envUpgradeDowntime = "APP_UPGRADE_EST_DOWNTIME_SECONDS"
	// fallbackDowntimeSeconds matches the restart-and-health window of a normal upgrade.
	fallbackDowntimeSeconds = 15
	restartBehaviour        = "the control plane stops and starts once; app containers keep running and agents reconnect when it is back"
)

func (rt *Router) fillPlanHost(plan *selfUpgradePlanResource) {
	plan.DowntimeSeconds = fallbackDowntimeSeconds
	if n, err := strconv.Atoi(os.Getenv(envUpgradeDowntime)); err == nil && n > 0 {
		plan.DowntimeSeconds = n
	}
	plan.Restart = restartBehaviour
	plan.Backup.WillTake = true
	plan.Backup.VerifyRestore = rt.runtimeSettings.Bool(context.Background(), runtimesettings.KeyUpgradeVerifyBackup)
	if rt.dataDir == "" {
		return
	}
	var exeSize int64
	if exe, err := os.Executable(); err == nil {
		if fi, err := os.Stat(exe); err == nil {
			exeSize = fi.Size()
		}
	}
	var dbSize int64
	if fi, err := os.Stat(filepath.Join(rt.dataDir, liveDBFile)); err == nil {
		dbSize = fi.Size()
	}
	var free int64
	freeErr := errors.New("data dir free space unavailable")
	if f := rt.dataDirFreeBytes(); f != nil {
		free, freeErr = f()
	}
	plan.Disk = selfupgrade.PlanDisk(free, freeErr, dbSize, exeSize, os.Getenv("APP_UPGRADE_MIN_FREE_BYTES"))
	plan.Backup.Dir = filepath.Join(rt.dataDir, cpbackup.DirName)
	if rt.selfUpgrade.container != nil {
		// No host command restores a container; the rollback is automatic.
		plan.Disk = rt.selfUpgrade.container.Disk()
		return
	}
	if localInstallKind() != "" {
		return
	}
	plan.Backup.RestoreCommand = "sudo systemctl stop levelrail && sudo levelrail restore-db " + filepath.Join(plan.Backup.Dir, "NAME")
}

const errEdgeNotApplicable = "edge builds are container images, not release binaries: pull the image instead, or switch the channel to beta or stable"

var selfUpgradeSteps = []string{
	selfupgrade.StepDownload, selfupgrade.StepChecksum, selfupgrade.StepSignature, selfupgrade.StepProbe,
	selfupgrade.StepBackup, selfupgrade.StepMigrationCheck, selfupgrade.StepStop, selfupgrade.StepSwap,
	selfupgrade.StepStart, selfupgrade.StepHealth,
}

// fillPlanSchema adds the schema versions, the migration count and the exact
// rollback commands so an operator can judge an upgrade before running it.
func (rt *Router) fillPlanSchema(ctx context.Context, plan *selfUpgradePlanResource, r upgrade.HistoryRelease) {
	db := rt.liveSchemaVersion(ctx)
	target := rt.releaseHist.schemaFor(ctx, r)
	plan.DBSchemaVersion, plan.TargetSchemaVersion = optInt(db), optInt(target)
	if db >= 0 && target >= 0 {
		if n, err := store.MigrationsBetween(db, target); err == nil {
			plan.PendingMigrations = &n
		}
		if mp, err := selfupgrade.PlanMigrations(db, target); err == nil && len(mp.Pending) > 0 {
			plan.PendingMigrationList, plan.PendingMigrationSource, plan.PendingMigrationNote = mp.Pending, mp.Source, mp.Note
		}
	}
	if rt.selfUpgrade.container != nil || localInstallKind() != "" {
		return
	}
	plan.RollbackCommands = []string{
		"levelrail-cli upgrade --rollback-plan " + version.Version,
		"sudo levelrail rollback",
	}
}

func (rt *Router) buildSelfUpgradePlan(ctx context.Context, target string) (selfUpgradePlanResource, int, string) {
	plan := selfUpgradePlanResource{CurrentVersion: version.Version, TargetVersion: target, Breaking: []selfUpgradeBreaking{}, Skipped: []selfUpgradeSkipped{}, Steps: selfUpgradeSteps}
	if !selfupgrade.ValidTag(target) {
		return plan, http.StatusBadRequest, "target must be a release tag such as v1.2.3"
	}
	if cmp, ok := semver.Compare(target, version.Version); ok && cmp <= 0 {
		return plan, http.StatusConflict, "target is not newer than the running version; use rollback to go back"
	}
	plan.Command = "sudo levelrail self-upgrade --to " + target
	ackFlag := " --ack "
	if rt.selfUpgrade.container != nil {
		plan.Command, ackFlag, plan.Steps = containerUpgradeCLI+" --version "+target, " --ack-breaking ", selfupgrade.ContainerSteps
	}
	switch localInstallKind() {
	case installKindMacVM:
		plan.Command = macVMUpgradeCommand
	case installKindLocalDev:
		plan.Command = localDevUpdateCommand
	}
	rt.fillPlanHost(&plan)
	releases, fromFallback, err := rt.selfUpgrade.releasesWithSource(ctx)
	if err == nil {
		notes := make([]selfupgrade.ReleaseNotes, 0, len(releases))
		known := false
		for _, r := range releases {
			notes = append(notes, selfupgrade.ReleaseNotes{Tag: r.Tag, Body: r.Body})
			known = known || r.Tag == target
			if r.Tag == target && rt.releaseHist != nil {
				rt.fillPlanSchema(ctx, &plan, r)
			}
		}
		if !known {
			return plan, http.StatusNotFound, "that release was not found"
		}
		plan.NotesAvailable = !fromFallback
		if fromFallback {
			plan.NotesSource = notesSourceFallback
		}
		plan.Skipped = skippedReleases(releases, version.Version, target)
		for _, b := range selfupgrade.BreakingBetween(notes, version.Version, target) {
			plan.Breaking = append(plan.Breaking, selfUpgradeBreaking{ID: b.ID, Version: b.Version, Summary: b.Summary, RequiresAck: b.RequiresAck})
		}
	}
	plan.CanApply, plan.CannotApplyWhy = rt.selfUpgrade.canLaunch()
	if rt.dataDir != "" {
		pin, pinned, _ := selfupgrade.ReadPin(rt.dataDir)
		plan.SignaturePinned, plan.SignaturePinnedVersion = pinned, pin.Version
	}
	if len(plan.Breaking) > 0 {
		ids := make([]string, 0, len(plan.Breaking))
		for _, b := range plan.Breaking {
			if b.RequiresAck {
				ids = append(ids, b.ID)
			}
		}
		if len(ids) > 0 {
			plan.Command += ackFlag + strings.Join(ids, ",")
		}
	}
	if rt.selfUpgrade.container != nil && !plan.CanApply {
		// The one-click command cannot work here, so show the manual recreate.
		if manual := rt.selfUpgrade.container.Install().ManualCommand; manual != "" {
			plan.Command = manual
		}
	}
	return plan, http.StatusOK, ""
}

// handleSelfUpgradePlan handles GET /api/v1/updates/self-upgrade/plan?target=:
// the breaking changes between the running version and target, and whether
// this host can apply the upgrade from the dashboard.
func (rt *Router) handleSelfUpgradePlan(w http.ResponseWriter, r *http.Request) {
	if rt.selfUpgrade == nil {
		writeError(w, http.StatusNotImplemented, "self-upgrade is not configured")
		return
	}
	target := strings.TrimSpace(r.URL.Query().Get("target"))
	if target == "" {
		release, known := rt.latestReleaseForCurrentChannel(r.Context())
		if !known || release == nil {
			writeError(w, http.StatusBadGateway, "the latest release could not be fetched")
			return
		}
		if g := buildEdgeGuidance(release); g != nil {
			writeJSON(w, http.StatusOK, edgePlan(release.Tag, g))
			return
		}
		target = release.Tag
	}
	plan, status, msg := rt.buildSelfUpgradePlan(r.Context(), target)
	if status != http.StatusOK {
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

type selfUpgradeStartRequest struct {
	Target string   `json:"target"`
	Ack    []string `json:"ack"`
	// SkipBackup upgrades even when the pre-upgrade backup fails.
	SkipBackup bool `json:"skip_backup,omitempty"`
	// Anyway upgrades over running work; CutOff holds the keys of the work the person was shown.
	Anyway bool     `json:"upgrade_anyway,omitempty"`
	CutOff []string `json:"cut_off,omitempty"`
}

// handleSelfUpgradeStart handles POST /api/v1/updates/self-upgrade. Root only.
// It validates the target and the acknowledgements, then hands the work to a
// transient host unit: the control plane being replaced cannot do it itself.
func (rt *Router) handleSelfUpgradeStart(w http.ResponseWriter, r *http.Request) {
	if rt.selfUpgrade == nil {
		writeError(w, http.StatusNotImplemented, "self-upgrade is not configured")
		return
	}
	var req selfUpgradeStartRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.Ack) > maxAckIDs {
		writeError(w, http.StatusBadRequest, "too many acknowledgements")
		return
	}
	if isEdgeTag(req.Target) {
		writeError(w, http.StatusBadRequest, errEdgeNotApplicable)
		return
	}
	plan, status, msg := rt.buildSelfUpgradePlan(r.Context(), strings.TrimSpace(req.Target))
	if status != http.StatusOK {
		writeError(w, status, msg)
		return
	}
	if !plan.NotesAvailable {
		writeError(w, http.StatusBadGateway, "release notes could not be fetched, so breaking changes cannot be checked. Run the command on the host with --skip-notes-check if you accept that")
		return
	}
	if !plan.CanApply {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "this host cannot apply the upgrade from the dashboard: " + plan.CannotApplyWhy, "command": plan.Command})
		return
	}
	breaking := make([]selfupgrade.Breaking, 0, len(plan.Breaking))
	for _, b := range plan.Breaking {
		breaking = append(breaking, selfupgrade.Breaking{ID: b.ID, RequiresAck: b.RequiresAck})
	}
	if missing := selfupgrade.MissingAcks(breaking, req.Ack); len(missing) > 0 {
		ids := make([]string, 0, len(missing))
		for _, m := range missing {
			ids = append(ids, m.ID)
		}
		writeJSON(w, http.StatusConflict, map[string]any{"error": "breaking changes need acknowledgement", "missing_ack": ids})
		return
	}
	rt.reapUpgrades(r.Context())
	id, err := rt.runningSelfUpgradeID()
	if err != nil {
		rt.logger.Error("api: read self-upgrade journal failed", slog.String("error", err.Error()))
		writeError(w, http.StatusConflict, "the upgrade journal cannot be read, so another upgrade may be running")
		return
	}
	if id != "" {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "an upgrade is already running", "running_attempt_id": id})
		return
	}
	_, actorID, actorName, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "cannot resolve the requesting user")
		return
	}
	// Last, right before the launch: work can have started since the page was loaded.
	if !rt.allowRunningWork(w, r, req.Anyway, req.CutOff) {
		return
	}
	initiator := "dashboard:" + sanitizeInitiator(firstNonEmpty(actorName, actorID))
	args := []string{"--to", plan.TargetVersion, "--yes", "--initiator", initiator, "--json"}
	if len(req.Ack) > 0 {
		args = append(args, "--ack", strings.Join(req.Ack, ","))
	}
	if req.SkipBackup {
		args = append(args, "--skip-backup")
	}
	if err := rt.selfUpgrade.launch(r.Context(), args); err != nil {
		rt.logger.Error("api: start self-upgrade failed", slog.String("target", plan.TargetVersion), slog.String("error", err.Error()))
		if errors.Is(err, selfupgrade.ErrBusy) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not start the upgrade on the host")
		return
	}
	rt.logger.Info("api: self-upgrade started", slog.String("from", version.Version), slog.String("to", plan.TargetVersion), slog.String("initiator", initiator))
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "started", "target_version": plan.TargetVersion})
}

func sanitizeInitiator(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '@', r == '-':
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 48 {
		out = out[:48]
	}
	if out == "" {
		return "unknown"
	}
	return out
}

type selfUpgradeStepItem struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Detail     string `json:"detail"`
	At         string `json:"at"`
	DurationMS int64  `json:"duration_ms"`
	// Warnings are checks that did not pass and did not stop the upgrade.
	Warnings []selfupgrade.Warning `json:"warnings,omitempty"`
	// Check and Temporary describe a failed step: the check that blocked and whether a retry can pass it.
	Check     string `json:"check,omitempty"`
	Temporary bool   `json:"temporary,omitempty"`
}

type selfUpgradeLogItem struct {
	At   string `json:"at"`
	Step string `json:"step"`
	Line string `json:"line"`
}

type selfUpgradeAttemptItem struct {
	ID          string                `json:"id"`
	FromVersion string                `json:"from_version"`
	ToVersion   string                `json:"to_version"`
	FromSchema  int                   `json:"from_schema"`
	ToSchema    int                   `json:"to_schema"`
	Initiator   string                `json:"initiator"`
	Outcome     string                `json:"outcome"`
	FailedStep  string                `json:"failed_step"`
	Error       string                `json:"error"`
	BackupName  string                `json:"backup_name"`
	Acked       []string              `json:"acked"`
	Steps       []selfUpgradeStepItem `json:"steps"`
	CurrentStep string                `json:"current_step"`
	Log         []selfUpgradeLogItem  `json:"log"`
	StartedAt   string                `json:"started_at"`
	FinishedAt  string                `json:"finished_at"`
	// DatabaseRestored and RolledBackMinutes say whether a rollback put the
	// database snapshot back and how many minutes of changes it discarded.
	DatabaseRestored  bool `json:"database_restored"`
	RolledBackMinutes int  `json:"rolled_back_minutes"`
	// Failure types the failed step and names the buttons that can fix it.
	Failure *selfupgrade.StepFailure `json:"failure,omitempty"`
	// newest marks the latest started attempt, the only one that may be rolled back.
	newest bool
}

// handleSelfUpgradeAttempts handles GET /api/v1/updates/self-upgrade/attempts.
// It first folds any host journal into the database so a run in progress or
// a rolled-back one shows up without waiting for the next boot.
func (rt *Router) handleSelfUpgradeAttempts(w http.ResponseWriter, r *http.Request) {
	if rt.selfUpgrade == nil {
		writeJSON(w, http.StatusOK, map[string]any{"attempts": []selfUpgradeAttemptItem{}})
		return
	}
	live := map[string]selfupgrade.Attempt{}
	if rt.dataDir != "" {
		j := selfupgrade.NewJournal(rt.dataDir)
		rt.reapUpgrades(r.Context())
		if list, err := j.List(); err == nil {
			for _, a := range list {
				live[a.ID] = a
			}
		}
	}
	rows, err := rt.selfUpgrade.store.ListSelfUpgradeAttempts(r.Context(), selfUpgradeListLimit)
	if err != nil {
		rt.internalError(w, "api: list self-upgrade attempts failed", err)
		return
	}
	out := make([]selfUpgradeAttemptItem, 0, len(rows))
	for i, row := range rows {
		item := toSelfUpgradeItem(row)
		item.newest = i == 0
		if a, ok := live[row.ID]; ok {
			item.CurrentStep = a.Current
			for _, l := range a.Log {
				item.Log = append(item.Log, selfUpgradeLogItem{At: l.At.UTC().Format(time.RFC3339), Step: l.Step, Line: l.Line})
			}
		}
		item.Failure = rt.attemptFailure(r.Context(), item)
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"attempts": out})
}

func toSelfUpgradeItem(row store.SelfUpgradeAttempt) selfUpgradeAttemptItem {
	item := selfUpgradeAttemptItem{
		ID: row.ID, FromVersion: row.FromVersion, ToVersion: row.ToVersion, FromSchema: row.FromSchema, ToSchema: row.ToSchema,
		Initiator: row.Initiator, Outcome: row.Outcome, FailedStep: row.FailedStep, Error: row.Error, BackupName: row.BackupName,
		Acked: []string{}, Steps: []selfUpgradeStepItem{}, Log: []selfUpgradeLogItem{}, StartedAt: row.StartedAt, FinishedAt: row.FinishedAt,
		DatabaseRestored: row.DatabaseRestored, RolledBackMinutes: max(row.RolledBackMinutes, 0),
	}
	_ = json.Unmarshal([]byte(row.AckedJSON), &item.Acked)
	var steps []selfupgrade.StepRecord
	if json.Unmarshal([]byte(row.StepsJSON), &steps) == nil {
		for _, s := range steps {
			item.Steps = append(item.Steps, selfUpgradeStepItem{
				Name: s.Name, Status: s.Status, Detail: s.Detail, At: s.At.UTC().Format(time.RFC3339), DurationMS: s.DurationMS,
				Warnings: s.Warnings, Check: s.Check, Temporary: s.Temporary,
			})
		}
	}
	return item
}

func edgePlan(tag string, g *edgeGuidance) selfUpgradePlanResource {
	cmd := g.RecreateCommand
	if g.Installable {
		cmd = g.PullCommand + " && " + g.RecreateCommand
	}
	return selfUpgradePlanResource{
		CurrentVersion: version.Version, TargetVersion: tag, Breaking: []selfUpgradeBreaking{}, Steps: []string{},
		CannotApplyWhy: errEdgeNotApplicable, Command: cmd, Edge: g,
	}
}

// skippedReleases returns the notes of every release newer than current and
// no newer than target, oldest first, each with its breaking changes.
func skippedReleases(all []upgrade.HistoryRelease, current, target string) []selfUpgradeSkipped {
	out := []selfUpgradeSkipped{}
	for _, r := range all {
		newer, ok1 := semver.Compare(r.Tag, current)
		upTo, ok2 := semver.Compare(r.Tag, target)
		if !ok1 || !ok2 || newer <= 0 || upTo > 0 {
			continue
		}
		item := selfUpgradeSkipped{Version: r.Tag, Notes: truncateRunes(cleanReleaseNotes(r.Body), releaseNotesHistoryMx), Breaking: []selfUpgradeBreaking{}}
		for _, b := range selfupgrade.ParseBreaking(r.Tag, r.Body) {
			item.Breaking = append(item.Breaking, selfUpgradeBreaking{ID: b.ID, Version: b.Version, Summary: b.Summary, RequiresAck: b.RequiresAck})
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		c, ok := semver.Compare(out[i].Version, out[j].Version)
		return ok && c < 0
	})
	return out
}
