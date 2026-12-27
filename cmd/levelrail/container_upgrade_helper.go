package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/upgradehistory"
)

const (
	envContainerStopTimeout     = "APP_UPGRADE_STOP_TIMEOUT_SECONDS"
	defaultContainerStopTimeout = 60 * time.Second
	containerProbeTimeout       = 2 * time.Minute
	containerHealthInterval     = 2 * time.Second
)

func containerStopTimeout() time.Duration {
	// ref: 90abe587a5eb
	if n, err := strconv.Atoi(os.Getenv(envContainerStopTimeout)); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return defaultContainerStopTimeout
}

// runContainerUpgrade implements the hidden "container-upgrade" command. The
// control plane starts it from the new image in a detached container; it stops
// the old one, replaces it, and puts it back when the new release fails.
func runContainerUpgrade(ctx context.Context, args []string, dataDir string, logger *slog.Logger) error {
	fs := flag.NewFlagSet(containerUpgradeCommand, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	attempt := fs.String("attempt", "", "")
	name := fs.String("container", "", "")
	if err := fs.Parse(args); err != nil || *attempt == "" || *name == "" {
		return errors.New("this command is started by the server during an upgrade, not by hand")
	}
	// A stop signal must not leave both containers down; a reboot resumes from the journal.
	signal.Ignore(syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	client, err := docker.NewClient()
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	journal := selfupgrade.NewJournal(dataDir)
	a, h, err := journal.LoadHandoff(*attempt)
	if errors.Is(err, os.ErrNotExist) {
		// Already finished: only this container is left to clean up.
		return client.RemoveUpgradeHelper(ctx, *name)
	}
	if err != nil {
		return err
	}
	if h.ContainerName != *name {
		return errors.New("the upgrade handoff is for another container")
	}
	s := &containerSwitch{client: client, h: h, attempt: a.ID, dataDir: dataDir, live: filepath.Join(dataDir, storeFilename), stopTimeout: containerStopTimeout()}
	d, err := s.deps(ctx, a, journal, logger)
	if err != nil {
		// Without the old container there is nothing to switch or roll back to.
		if id, lerr := client.LookupContainer(ctx, h.ContainerID); lerr != nil || id != "" {
			return err
		}
		if err := selfupgrade.CloseLost(journal, a, errors.New("the previous container was removed during the upgrade")); err != nil {
			return err
		}
		return client.RemoveUpgradeHelper(ctx, *name)
	}
	got, err := selfupgrade.SwitchContainer(ctx, d, a, selfupgrade.SwitchOptions{HealthTimeout: h.HealthTimeout, SoakWindow: h.SoakWindow})
	if errors.Is(err, selfupgrade.ErrRollbackRetry) {
		// Keep the handoff: the restart policy runs this command again.
		return err
	}
	if err != nil {
		logger.Error("container upgrade did not succeed", slog.String("attempt", got.ID), slog.String("outcome", got.Outcome), slog.String("error", err.Error()))
	} else {
		logger.Info("container upgrade finished", slog.String("attempt", got.ID), slog.String("outcome", got.Outcome))
	}
	journal.RemoveHandoff(a.ID)
	selfupgrade.PruneArchives(dataDir, h.KeepArchives)
	// Last act: this removes the container the process runs in.
	return client.RemoveUpgradeHelper(ctx, *name)
}

// containerSwitch swaps the old container for the new one and back.
type containerSwitch struct {
	client        *docker.Client
	h             selfupgrade.Handoff
	attempt       string
	dataDir, live string
	stopTimeout   time.Duration
	old           *docker.SelfContainer
	oldExe        string
}

func (s *containerSwitch) deps(ctx context.Context, a selfupgrade.Attempt, journal *selfupgrade.Journal, logger *slog.Logger) (selfupgrade.ContainerSwitchDeps, error) {
	old, err := s.client.InspectSelfContainer(ctx, s.h.ContainerID)
	switch {
	case err == nil:
		s.old, s.oldExe = old, old.Entrypoint()
	case a.Outcome == selfupgrade.OutcomeSucceeded:
		// Settled before a crash, so the old container is already gone.
	default:
		return selfupgrade.ContainerSwitchDeps{}, err
	}
	d := selfupgrade.ContainerSwitchDeps{Deps: containerDeps(s.live, a.Initiator, journal, logger)}
	d.Limits = selfupgrade.LimitsFromEnv(os.Getenv)
	d.Stop = s.stop
	d.Start = s.startOld
	d.WaitHealthy = func(ctx context.Context, t time.Duration) error {
		return s.waitHealthy(ctx, s.h.ContainerID, s.oldExe, t)
	}
	d.RestoreDB = func(ctx context.Context, archive string) (string, error) {
		var kept string
		_, err := swapWithHold(s.dataDir, orphans.HoldKindUpgradeRollback, backupTimeOf(archive), func() error {
			var swapErr error
			kept, swapErr = selfupgrade.RestoreArchive(ctx, s.dataDir, archive, time.Now())
			return swapErr
		})
		return kept, err
	}
	d.Archive = func(ctx context.Context) (selfupgrade.ArchiveInfo, error) {
		return selfupgrade.CreateArchive(ctx, s.dataDir, a.ID)
	}
	d.WriteMarker = func(_ context.Context, a selfupgrade.Attempt) error {
		return upgradehistory.WriteMarker(s.dataDir, upgradehistory.Marker{
			ToVersion: a.ToVersion, Initiator: a.Initiator, Method: upgradehistory.MethodSelfUpgrade,
			BackupName: a.BackupName, Reason: "container upgrade " + a.ID, WrittenAt: time.Now().UTC(),
		})
	}
	d.ClearMarker = func() { upgradehistory.ClearMarker(s.dataDir) }
	d.Create = s.create
	d.StartNew = func(ctx context.Context) error {
		id, err := s.newID(ctx)
		if err != nil {
			return err
		}
		return s.client.Start(ctx, id)
	}
	d.Verify = func(ctx context.Context, window time.Duration, want selfupgrade.VerifyExpect) (string, error) {
		return verifyReleaseWith(ctx, s.newHealthy, s.newAgentListener, s.live, window, want)
	}
	d.SoakProbe = func(ctx context.Context) error { return s.newHealthy(ctx, soakProbeTimeout) }
	d.Settle = func(ctx context.Context) { s.settle(ctx, logger) }
	return d, nil
}

// parkedName is what the old container is called while the new one holds its name.
func (s *containerSwitch) parkedName() string { return s.h.ContainerName + "-before-" + s.attempt }

// newID returns the container that took over the name, or an error when none did.
func (s *containerSwitch) newID(ctx context.Context) (string, error) {
	id, err := s.client.LookupContainer(ctx, s.h.ContainerName)
	if err == nil && (id == "" || id == s.h.ContainerID) {
		err = errors.New("the new container does not exist")
	}
	return id, err
}

func (s *containerSwitch) removeNew(ctx context.Context) error {
	id, err := s.client.LookupContainer(ctx, s.h.ContainerName)
	if err != nil || id == "" || id == s.h.ContainerID {
		return err
	}
	// A clean stop first, so SQLite can close its files.
	_ = s.client.Stop(ctx, id, s.stopTimeout)
	return s.client.Remove(ctx, id, true)
}

// stop ends both containers. The old one also loses its restart policy, or a
// reboot in the middle would start two servers on one database.
func (s *containerSwitch) stop(ctx context.Context) error {
	if err := s.removeNew(ctx); err != nil {
		return err
	}
	if err := s.client.SetRestartPolicy(ctx, s.h.ContainerID, "", 0); err != nil {
		return err
	}
	return s.client.Stop(ctx, s.h.ContainerID, s.stopTimeout)
}

func (s *containerSwitch) startOld(ctx context.Context) error {
	if err := s.removeNew(ctx); err != nil {
		return err
	}
	if err := s.client.RenameContainer(ctx, s.h.ContainerID, s.h.ContainerName); err != nil {
		return err
	}
	if err := s.client.SetRestartPolicy(ctx, s.h.ContainerID, s.h.RestartPolicy, s.h.RestartRetries); err != nil {
		return err
	}
	return s.client.Start(ctx, s.h.ContainerID)
}

func (s *containerSwitch) create(ctx context.Context) (string, error) {
	if err := s.client.RenameContainer(ctx, s.h.ContainerID, s.parkedName()); err != nil {
		return "", err
	}
	if _, err := s.client.CreateReplacement(ctx, s.old, s.h.ContainerName, s.h.NewImageRef, s.h.NewImageID, s.h.RestartPolicy, s.h.RestartRetries); err != nil {
		return "", err
	}
	detail := "container recreated from its live settings"
	if !movingTag(s.h.OldImageRef) {
		detail += "; if a compose file starts this server, change its image from " + s.h.OldImageRef + " to " + s.h.NewImageRef + " before you deploy it again"
	}
	return detail, nil
}

func (s *containerSwitch) newHealthy(ctx context.Context, timeout time.Duration) error {
	id, err := s.newID(ctx)
	if err != nil {
		return err
	}
	exe, err := s.client.ImageEntrypoint(ctx, s.h.NewImageRef)
	if err != nil {
		return err
	}
	return s.waitHealthy(ctx, id, exe, timeout)
}

// newAgentListener asks from inside the new container, because the helper may be on another network.
func (s *containerSwitch) newAgentListener(ctx context.Context) error {
	id, err := s.newID(ctx)
	if err != nil {
		return err
	}
	exe, err := s.client.ImageEntrypoint(ctx, s.h.NewImageRef)
	if err != nil {
		return err
	}
	return s.client.ExecQuiet(ctx, id, []string{exe, "healthcheck", healthcheckAgentsFlag})
}

// waitHealthy runs the server's own readiness check inside its container,
// which works in every network mode and on any listen address.
func (s *containerSwitch) waitHealthy(ctx context.Context, id, exe string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		err := s.client.ExecQuiet(ctx, id, []string{exe, "healthcheck", "--ready"})
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("not healthy within %s: %w", timeout, err)
		case <-time.After(containerHealthInterval):
		}
	}
}

// settle drops the old container. Its volumes and image stay.
func (s *containerSwitch) settle(ctx context.Context, logger *slog.Logger) {
	if movingTag(s.h.OldImageRef) {
		if err := s.client.TagImage(ctx, s.h.NewImageID, s.h.OldImageRef); err != nil {
			logger.Warn("local image tag not moved, a later compose up may start the old image", slog.String("error", err.Error()))
		}
	}
	id, err := s.client.LookupContainer(ctx, s.h.ContainerID)
	if err == nil && id != "" {
		err = s.client.Remove(ctx, id, true)
	}
	if err != nil {
		logger.Warn("previous container not removed", slog.String("error", err.Error()))
	}
}
