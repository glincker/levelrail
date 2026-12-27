package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/bundle"
	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/rollback"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
)

const (
	containerUpgradeCommand = "container-upgrade"
	containerSupportTTL     = 30 * time.Second
	containerInspectTimeout = 10 * time.Second
	envUpgradeMinFree       = "APP_UPGRADE_MIN_FREE_BYTES"
)

// containerHelperEnv are the non-secret variables a helper needs to find the
// data, reach the same Docker engine and keep the operator's limits.
var containerHelperEnv = []string{
	"APP_CONTAINER_RUNTIME_SOCKET", "DOCKER_HOST", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH", "DOCKER_API_VERSION",
	"APP_DOCKER_CALL_TIMEOUT", "APP_DOCKER_BOOT_TIMEOUT",
	selfupgrade.EnvHeartbeat, selfupgrade.EnvOrphanAfter, selfupgrade.EnvRollbackFloor, selfupgrade.EnvRollbackAttempts, envContainerStopTimeout,
}

// runsAsContainer is true in a container without its own systemd, where the
// upgrade replaces the container instead of the binary.
func runsAsContainer() bool {
	// ref: 545a44839ac2
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		return false
	}
	return docker.ReadSelf().InContainer
}

// containerUpgrader upgrades a control plane that runs as a Docker container.
// It implements api.ContainerUpgrader.
type containerUpgrader struct {
	dataDir, live string
	db            *store.DB
	brand         *brand.Brand
	logger        *slog.Logger
	client        *docker.Client
	clientErr     error

	mu        sync.Mutex
	busy      bool
	checkedAt time.Time
	blocker   string
	self      *docker.SelfContainer
	// seen is self even when an upgrade is blocked.
	seen        *docker.SelfContainer
	blockerCode string
}

// newContainerUpgrader returns nil unless this process runs as a container.
func newContainerUpgrader(dataDir string, db *store.DB, b *brand.Brand, logger *slog.Logger) *containerUpgrader {
	if !runsAsContainer() {
		return nil
	}
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	u := &containerUpgrader{dataDir: dataDir, live: filepath.Join(dataDir, storeFilename), db: db, brand: b, logger: logger}
	// Straight to the engine: the API guard refuses the socket mount a helper needs.
	u.client, u.clientErr = docker.NewClient()
	return u
}

// Supported reports whether this container can be replaced, and why not.
func (u *containerUpgrader) Supported() (bool, string) {
	_, why := u.inspect()
	return why == "", why
}

// Install implements api.ContainerUpgrader.
func (u *containerUpgrader) Install() api.InstallInfo {
	_, why := u.inspect()
	u.mu.Lock()
	seen, code := u.seen, u.blockerCode
	u.mu.Unlock()
	return containerInstall(seen, code, why, bundle.ServerImageRepo(u.brand.RepoSlug()))
}

// containerInstall describes the container; self is nil when the engine is out of reach.
func containerInstall(self *docker.SelfContainer, code, why, repo string) api.InstallInfo {
	info := api.InstallInfo{Kind: api.InstallContainer, Blocker: code, Reason: why}
	ref := repo + ":latest"
	if self != nil {
		info.Manager, info.Host = self.Manager(), self.Host()
		if movingTag(self.ImageRef()) {
			ref = self.ImageRef()
		} else {
			info.PinnedImage = self.ImageRef()
		}
	}
	info.ManualCommand = "docker pull " + ref
	if info.Manager == "compose" {
		info.ManualCommand = "docker compose pull && docker compose up -d"
	}
	switch code {
	case blockerNoSocket:
		info.FixCommand = "- /var/run/docker.sock:/var/run/docker.sock"
	case blockerSocketDenied:
		info.FixCommand = "stat -c %g /var/run/docker.sock"
	}
	return info
}

func (u *containerUpgrader) inspect() (*docker.SelfContainer, string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.checkedAt.IsZero() && time.Since(u.checkedAt) < containerSupportTTL {
		return u.self, u.blocker
	}
	u.seen, u.blockerCode, u.blocker = u.readSelf()
	u.self = u.seen
	if u.blocker != "" {
		u.self = nil
	}
	u.checkedAt = time.Now()
	return u.self, u.blocker
}

const (
	blockerNoSocket     = "no_socket"
	blockerSocketDenied = "socket_denied"
)

// readSelf returns the container even when blocked, so the page can say how it runs.
func (u *containerUpgrader) readSelf() (*docker.SelfContainer, string, string) {
	const noDocker = "this server runs in a container that cannot reach the Docker engine; mount /var/run/docker.sock into it"
	if u.clientErr != nil {
		return nil, blockerNoSocket, noDocker
	}
	if u.client.Runtime().Kind == docker.RuntimeKindPodman {
		return nil, "podman", "this server runs in a Podman container, which cannot be upgraded from here yet"
	}
	ctx, cancel := context.WithTimeout(context.Background(), containerInspectTimeout)
	defer cancel()
	if err := u.client.Ping(ctx); err != nil {
		if strings.Contains(err.Error(), "permission denied") {
			return nil, blockerSocketDenied, "this server cannot open the Docker socket: permission denied"
		}
		return nil, blockerNoSocket, noDocker
	}
	id := docker.ReadSelf().ID
	if id == "" {
		return nil, "no_container_id", "this server runs in a container but could not find its own container id"
	}
	self, err := u.client.InspectSelfContainer(ctx, id)
	if err != nil {
		return nil, "unknown_container", "the Docker engine does not know the container this server runs in"
	}
	if code, why := self.Blocker(u.dataDir); why != "" {
		return self, code, why
	}
	for _, m := range self.MountsUnder(u.dataDir) {
		if !selfupgrade.KeptInPlace(m) {
			return self, "nested_mount", "a separate volume is mounted inside the data directory at " + m + ", which a rollback could not restore"
		}
	}
	return self, "", ""
}

// PinnedImage returns the image reference when it names one release, which an
// automatic upgrade must not move away from.
func (u *containerUpgrader) PinnedImage() string {
	self, _ := u.inspect()
	if self == nil || movingTag(self.ImageRef()) {
		return ""
	}
	return self.ImageRef()
}

// Disk reports whether the data volume has room for the archive and the image.
func (u *containerUpgrader) Disk() selfupgrade.DiskReport {
	var image int64
	if self, _ := u.inspect(); self != nil {
		image = self.ImageBytes
	}
	free, err := dirFreeBytes(u.dataDir)
	size, serr := selfupgrade.DataSize(u.dataDir)
	return selfupgrade.PlanContainerDisk(free, errors.Join(err, serr), size, fileSize(u.live), image, os.Getenv(envUpgradeMinFree))
}

// Launch starts an upgrade in the background. args are the self-upgrade flags
// the API builds; only the release tag selects what is installed.
func (u *containerUpgrader) Launch(_ context.Context, args []string) error {
	f, err := parseSelfUpgradeFlags(args, io.Discard)
	if err != nil {
		return err
	}
	if f.to == "" || f.repo != "" || f.baseURL != "" {
		return errors.New("a container upgrade takes a release tag only")
	}
	self, why := u.inspect()
	if why != "" {
		return errors.New(why)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.busy {
		return selfupgrade.ErrBusy
	}
	if err := selfupgrade.NewJournal(u.dataDir).RequireIdle(); err != nil {
		return err
	}
	u.busy = true
	// Detached from the request; a stop of this process leaves an attempt the reaper closes.
	go func() { //nolint:gosec // the upgrade must outlive the request that started it
		defer func() {
			u.mu.Lock()
			u.busy, u.checkedAt = false, time.Time{}
			u.mu.Unlock()
		}()
		u.run(context.Background(), f, self)
	}()
	return nil
}

func (u *containerUpgrader) run(ctx context.Context, f selfUpgradeFlags, self *docker.SelfContainer) {
	journal := selfupgrade.NewJournal(u.dataDir)
	req, err := u.request(ctx, f)
	if err != nil {
		recordEarlyFailure(ctx, journal, u.live, u.logger, f.initiator, f.to, err)
		return
	}
	a, err := selfupgrade.PrepareContainer(ctx, u.prepareDeps(f, self, journal), req)
	if err != nil {
		u.logger.Error("container upgrade not applied", slog.String("attempt", a.ID), slog.String("outcome", a.Outcome), slog.String("error", err.Error()))
	} else {
		u.logger.Info("container upgrade handed to its helper", slog.String("attempt", a.ID), slog.String("to", a.ToVersion))
	}
	if a.Outcome != selfupgrade.OutcomeRunning {
		recordAttempt(ctx, u.live, journal, u.logger)
	}
}

func (u *containerUpgrader) request(ctx context.Context, f selfUpgradeFlags) (selfupgrade.Request, error) {
	if err := checkUpgradePath(version.Version, f.to, containerUpgradeCommand, u.logger); err != nil {
		return selfupgrade.Request{}, err
	}
	breaking, err := breakingFor(ctx, u.brand.RepoSlug(), version.Version, f.to)
	if err != nil {
		return selfupgrade.Request{}, fmt.Errorf("could not read release notes to check for breaking changes: %w", selfupgrade.Temporary(err))
	}
	return selfupgrade.Request{
		ID: newAttemptID(), CurrentVersion: version.Version, TargetVersion: f.to, Initiator: f.initiator,
		Breaking: breaking, Acked: splitIDs(f.ack), HealthTimeout: f.timeout, SoakWindow: soakWindow(ctx, u.live),
	}, nil
}

func (u *containerUpgrader) prepareDeps(f selfUpgradeFlags, self *docker.SelfContainer, journal *selfupgrade.Journal) selfupgrade.ContainerPrepareDeps {
	repo := u.brand.RepoSlug()
	limits := selfupgrade.LimitsFromEnv(os.Getenv)
	pulled := ""
	d := selfupgrade.ContainerPrepareDeps{Deps: containerDeps(u.live, f.initiator, journal, u.logger)}
	d.Limits = limits
	d.SkipBackup, d.SkipRestoreCheck = f.skipBackup, f.skipRestoreCheck
	d.AgentsOnline = func(ctx context.Context) (int, error) { return store.CountOnlineNodes(ctx, u.live) }
	d.Backup = func(ctx context.Context) (selfupgrade.BackupInfo, error) {
		info, err := cpbackup.NewManager(u.db, u.dataDir).CreateAutomatic(ctx)
		if err != nil {
			return selfupgrade.BackupInfo{}, err
		}
		return selfupgrade.BackupInfo{Name: info.Name, SnapshotPath: filepath.Join(u.dataDir, cpbackup.DirName, info.Name)}, nil
	}
	d.ConfirmBackup = selfupgrade.ConfirmBackup
	d.VerifyBackup = func(ctx context.Context, snapshot string) (string, error) {
		return verifySnapshot(ctx, u.dataDir, u.live, snapshot)
	}
	d.CheckDisk = func() error {
		if r := u.Disk(); r.Known && !r.OK {
			return fmt.Errorf("not enough free disk: %s: %w", r.Summary(), syscall.ENOSPC)
		}
		return nil
	}
	d.ResolveImage = func(ctx context.Context, tag string) (string, string, error) {
		return u.resolveImage(ctx, repo, tag, limits)
	}
	d.Pull = func(ctx context.Context, digest string, report func(selfupgrade.Progress)) error {
		ref, err := u.pull(ctx, repo, f.to, digest, limits.Deadline, report)
		pulled = ref
		return err
	}
	d.ProbeImage = func(ctx context.Context) (selfupgrade.ProbeInfo, error) { return u.probeImage(ctx, self, pulled) }
	d.MigrateImage = func(ctx context.Context, snapshot string) (int, error) {
		return u.migrateImage(ctx, self, pulled, snapshot)
	}
	d.Handoff = func(ctx context.Context, a selfupgrade.Attempt) error {
		imageID, err := u.client.InspectImageID(ctx, pulled)
		if err != nil {
			return err
		}
		policy, retries := self.RestartPolicy()
		keep, _ := restoreRetention(ctx, u.live)
		h := selfupgrade.Handoff{
			ContainerID: self.ID(), ContainerName: self.Name(), RestartPolicy: policy, RestartRetries: retries,
			OldImageRef: self.ImageRef(), NewImageRef: bundle.ServerImageRef(repo, f.to), NewImageID: imageID,
			HealthTimeout: f.timeout, SoakWindow: soakWindow(ctx, u.live), KeepArchives: keep,
		}
		if err := journal.SaveHandoff(a.ID, h); err != nil {
			return err
		}
		env := []string{"APP_DATA_DIR=" + u.dataDir}
		for _, k := range containerHelperEnv {
			if v := os.Getenv(k); v != "" {
				env = append(env, k+"="+v)
			}
		}
		args := []string{containerUpgradeCommand, "--attempt", a.ID, "--container", self.Name()}
		if err := u.client.StartUpgradeHelper(ctx, self, pulled, a.ID, args, env); err != nil {
			journal.RemoveHandoff(a.ID)
			return err
		}
		return nil
	}
	return d
}

// resolveImage returns the server image digest from the release's signed
// index. A container upgrade never accepts an unsigned release, whatever
// APP_INSTALL_VERIFY says, because nothing else ties the image to the release.
func (u *containerUpgrader) resolveImage(ctx context.Context, repo, tag string, limits selfupgrade.Limits) (digest, detail string, err error) {
	// Not the system temp dir: the container may have a read-only root.
	dir := filepath.Join(u.dataDir, selfupgrade.WorkDirName)
	defer func() { _ = os.RemoveAll(dir) }()
	base := os.Getenv(envReleaseBaseURL)
	if base == "" {
		base = "https://github.com/" + repo + "/releases/download"
	}
	fetcher := selfupgrade.Fetcher{BaseURL: base, AllowHTTP: os.Getenv(envInsecureMirror) == "1", Stall: limits.Stall, FallbackURLs: fallbackReleaseURLs(ctx, u.live)}
	index, sig, err := fetcher.FetchSigned(ctx, tag, bundle.ImagesIndexName, dir)
	if err != nil {
		return "", "", selfupgrade.Temporary(err)
	}
	detail, err = selfUpgradeSigner(selfupgrade.VerifyRequire, repo, u.dataDir, tag, u.logger, io.Discard).Verify(ctx, index, sig)
	if err != nil {
		return "", "", err
	}
	idx, err := bundle.ReadImagesIndex(index)
	if err != nil {
		return "", "", err
	}
	digest, err = idx.ServerDigest(repo, tag, runtime.GOARCH)
	return digest, detail + ", image " + digest, err
}

// pull fetches the image by its signed digest from the official registry or
// the configured mirrors and gives it the release tag. The engine rejects
// content that does not match the digest, whichever registry served it.
func (u *containerUpgrader) pull(ctx context.Context, repo, tag, digest string, deadline time.Duration, report func(selfupgrade.Progress)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	official := bundle.ServerImageRepo(repo)
	mirrors := runtimesettings.New(u.db, nil).List(ctx, runtimesettings.KeyRegistryMirrorFallbacks)
	var errs error
	seen := map[string]bool{}
	for _, name := range append([]string{official}, registrymirror.Candidates(official, mirrors)...) {
		if seen[name] {
			continue
		}
		seen[name] = true
		ref := name + "@" + digest
		err := u.client.PullWithProgress(ctx, ref, func(done, total int64) { report(selfupgrade.Progress{Bytes: done, Total: total}) })
		if err == nil {
			return ref, u.client.TagImage(ctx, ref, bundle.ServerImageRef(repo, tag))
		}
		if errs = errors.Join(errs, err); ctx.Err() != nil {
			break
		}
	}
	return "", errs
}

func (u *containerUpgrader) probeImage(ctx context.Context, self *docker.SelfContainer, ref string) (selfupgrade.ProbeInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, containerProbeTimeout)
	defer cancel()
	out, err := u.client.RunIsolated(ctx, self, ref, []string{"version", "--json"}, []string{"APP_DATA_DIR=/tmp", "HOME=/tmp"}, "")
	if err != nil {
		return selfupgrade.ProbeInfo{}, fmt.Errorf("run new image: %w", err)
	}
	var info versionInfo
	if err := json.Unmarshal(lastLine(out), &info); err != nil || info.Version == "" {
		return selfupgrade.ProbeInfo{}, errors.New("the new image did not report a version")
	}
	if !info.ContainerUpgrade {
		return selfupgrade.ProbeInfo{}, selfupgrade.ErrNoHelper
	}
	return selfupgrade.ProbeInfo{Version: info.Version, Schema: info.SchemaVersion}, nil
}

func (u *containerUpgrader) migrateImage(ctx context.Context, self *docker.SelfContainer, ref, snapshot string) (int, error) {
	scratch, err := os.MkdirTemp(u.dataDir, "migrate-check-")
	if err != nil {
		return -1, fmt.Errorf("%w: create scratch directory: %w", selfupgrade.ErrCheckInconclusive, err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	copyPath := filepath.Join(scratch, storeFilename)
	if err := copyFile(snapshot, copyPath); err != nil {
		return -1, fmt.Errorf("%w: copy snapshot for the dry run: %w", selfupgrade.ErrCheckInconclusive, err)
	}
	ctx, cancel := context.WithTimeout(ctx, migrateCheckTimeout)
	defer cancel()
	out, err := u.client.RunIsolated(ctx, self, ref, []string{"migrate-check", "--db", copyPath, "--json"},
		[]string{"APP_DATA_DIR=" + scratch, "HOME=/tmp"}, u.dataDir)
	if err != nil {
		// Only the new release's own refusal is an answer; one that was killed or did not start gave none.
		var exit *docker.CheckExitError
		if !errors.As(err, &exit) || exit.Killed() {
			err = fmt.Errorf("%w: %w", selfupgrade.ErrCheckInconclusive, err)
		}
		return -1, err
	}
	var res migrateCheckResult
	if err := json.Unmarshal(lastLine(out), &res); err != nil {
		return -1, fmt.Errorf("%w: unreadable migrate-check output", selfupgrade.ErrCheckInconclusive)
	}
	return res.SchemaAfter, nil
}

// closeLostUpgrades ends attempts whose helper container is gone or keeps failing, so a
// lost helper cannot block upgrades forever. It returns when ctx ends.
func (u *containerUpgrader) closeLostUpgrades(ctx context.Context) {
	limits := selfupgrade.LimitsFromEnv(os.Getenv)
	journal := selfupgrade.NewJournal(u.dataDir)
	t := time.NewTicker(limits.OrphanAfter)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		running, err := journal.Running()
		if err != nil || u.clientErr != nil {
			continue
		}
		for _, a := range running {
			_, h, err := journal.LoadHandoff(a.ID)
			if err != nil || !selfupgrade.Orphaned(journal, a, time.Now(), limits) {
				continue
			}
			if err := u.client.RemoveLostUpgradeHelper(ctx, h.ContainerName); err != nil {
				continue
			}
			if err := selfupgrade.CloseLost(journal, a, errors.New("the upgrade helper disappeared before it finished; this server is running "+version.Version)); err != nil {
				u.logger.Warn("lost upgrade not closed", slog.String("attempt", a.ID), slog.String("error", err.Error()))
			}
		}
	}
}

// containerDeps are the operations both halves of a container upgrade share.
func containerDeps(live, initiator string, journal *selfupgrade.Journal, logger *slog.Logger) selfupgrade.Deps {
	return selfupgrade.Deps{
		Journal: journal, Log: logger, Now: time.Now, Container: true,
		DBSchema: func(ctx context.Context) (int, error) { return rollback.DBSchemaVersion(ctx, live) },
		Audit: func(ctx context.Context, detail string) error {
			return rollback.WriteAudit(ctx, live, initiator, detail, time.Now())
		},
	}
}

func verifySnapshot(ctx context.Context, dataDir, live, snapshot string) (string, error) {
	if !verifyBackupEnabled(ctx, live) {
		return "restore check off (upgrade.verify_backup is false)", nil
	}
	return selfupgrade.VerifyBackup(ctx, selfupgrade.BackupVerifyOptions{
		Snapshot: snapshot, ScratchBase: dataDir, FreeBytes: dirFreeBytes,
		Restore:  func(scratch, snap string) (string, error) { return rollback.SwapInBackup(scratch, snap, time.Now()) },
		KeyFiles: []string{filepath.Join(dataDir, masterKeyFilename), selfupgrade.PinPath(dataDir)},
	})
}

// movingTag reports whether ref follows a channel, so its local tag must move
// with the upgrade: otherwise the next compose up would start the old image.
func movingTag(ref string) bool {
	if ref == "" || strings.Contains(ref, "@") || strings.HasPrefix(ref, "sha256:") {
		return false
	}
	tag := "latest"
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		tag = ref[i+1:]
	}
	return !rollback.ValidVersion(tag) && !rollback.ValidVersion("v"+tag)
}
