package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/rollback"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
)

const (
	envVerifyWindow     = "APP_UPGRADE_VERIFY_WINDOW"
	defaultVerifyWindow = 3 * time.Minute
	unitDir             = "/etc/systemd/system"
	agentPollInterval   = 2 * time.Second

	agentListenerTries   = 3
	agentListenerTimeout = 5 * time.Second
)

// verifyWindow is how long a new release gets to pass verification.
func verifyWindow() time.Duration { return envDuration(envVerifyWindow, defaultVerifyWindow) }

// roSettings serves saved runtime settings from the live database file so the
// upgrade command honors changes made in the dashboard.
type roSettings struct{ path string }

func (r roSettings) ListRuntimeSettings(ctx context.Context) ([]store.RuntimeSettingRow, error) {
	return store.ListRuntimeSettingsReadOnly(ctx, r.path)
}

func (roSettings) SetRuntimeSetting(context.Context, string, string, string, time.Time) error {
	return errors.New("read only")
}

func (roSettings) DeleteRuntimeSetting(context.Context, string) error {
	return errors.New("read only")
}

func restoreRetention(ctx context.Context, live string) (int, int64) {
	svc := runtimesettings.New(roSettings{path: live}, nil)
	return svc.Int(ctx, runtimesettings.KeyUpdatesRestorePointsKeep),
		int64(svc.Int(ctx, runtimesettings.KeyUpdatesRestorePointsMaxMB)) << 20
}

// wireSafetyNet adds the restore point, the post-upgrade verification and the
// unit file restore to deps.
func wireSafetyNet(deps *selfupgrade.Deps, name, dataDir, live, healthBase string, logger *slog.Logger) {
	rp := selfupgrade.NewRestorePoints(dataDir)
	unitPath := filepath.Join(unitDir, name+".service")
	deps.RestorePoint = func(ctx context.Context, a selfupgrade.Attempt, snapshotPath string) (string, error) {
		pt, err := rp.Create(selfupgrade.RestorePoint{
			ID: "rp-" + a.ID, Version: a.FromVersion, Schema: a.FromSchema, AttemptID: a.ID, CreatedAt: a.SnapshotAt,
		}, snapshotPath, deps.BinaryPath, unitPath)
		if err != nil {
			return "", err
		}
		keys, err := keyFiles(dataDir, serviceEnv(ctx, name, envMasterKeyFile))
		if err == nil {
			err = rp.KeepKeys(pt.ID, keys)
		}
		if err != nil {
			rp.Remove(pt.ID)
			return "", err
		}
		count, maxBytes := restoreRetention(context.Background(), live)
		if dropped, perr := rp.Prune(count, maxBytes); perr != nil {
			logger.Warn("restore point pruning failed", slog.String("error", perr.Error()))
		} else if len(dropped) > 0 {
			logger.Info("old restore points removed", slog.Int("removed", len(dropped)))
		}
		if keys[masterKeyFilename] == "" && os.Getenv(selfupgrade.EnvMasterKeyInEnv) == "" && serviceEnv(ctx, name, "APP_MASTER_KEY") == "" {
			return pt.ID, selfupgrade.ErrNoMasterKeyCopy
		}
		return pt.ID, nil
	}
	listener := func(ctx context.Context) error {
		return dialAgentListener(ctx, cmp.Or(serviceEnv(ctx, name, "APP_AGENT_ADDR"), defaultAgentAddr))
	}
	// The address may be set where this command cannot read it, so a closed port only counts
	// against the new release when the old one answered there.
	answeredBefore := false
	deps.AgentsOnline = func(ctx context.Context) (int, error) {
		answeredBefore = probeAgentListener(ctx, listener) == nil
		return store.CountOnlineNodes(ctx, live)
	}
	deps.Verify = func(ctx context.Context, window time.Duration, want selfupgrade.VerifyExpect) (string, error) {
		wait := func(ctx context.Context, t time.Duration) error { return rollback.WaitHealthy(ctx, healthBase, t) }
		return verifyReleaseWith(ctx, wait, func(ctx context.Context) error {
			if !answeredBefore {
				return nil
			}
			return listener(ctx)
		}, live, window, want)
	}
	deps.RestoreUnit = func(ctx context.Context, saved string) error { return restoreUnit(ctx, saved, unitPath) }
}

// keyFiles are the files the stored secrets and the agents cannot do without, plus the signature
// pin, by the name each gets in a restore point. masterKeyFile is the server's APP_MASTER_KEY_FILE.
func keyFiles(dataDir, masterKeyFile string) (map[string]string, error) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return nil, fmt.Errorf("list key files: %w", err)
	}
	// Stat, not the directory entry: a key kept elsewhere is often a link here.
	isFile := func(path string) bool {
		st, err := os.Stat(path)
		return err == nil && st.Mode().IsRegular()
	}
	out := map[string]string{}
	for _, e := range entries {
		path := filepath.Join(dataDir, e.Name())
		if (filepath.Ext(path) == ".key" || e.Name() == agentCAKeyFilename) && isFile(path) {
			out[e.Name()] = path
		}
	}
	if pin := selfupgrade.PinPath(dataDir); isFile(pin) {
		out[filepath.Base(pin)] = pin
	}
	// Only the file the server really reads counts as the master key.
	delete(out, masterKeyFilename)
	if path, err := masterKeyPathWith(dataDir, masterKeyFile); err == nil && isFile(path) {
		out[masterKeyFilename] = path
	}
	return out, nil
}

// verifyReleaseWith checks readiness (which includes the reconcile engine), that
// the database is at the release's schema head, and that agents came back.
// Missing agents give ErrAgentsMissing together with the detail of what did pass,
// unless none came back and the server does not listen for them.
func verifyReleaseWith(ctx context.Context, wait func(context.Context, time.Duration) error, listener func(context.Context) error, live string, window time.Duration, want selfupgrade.VerifyExpect) (string, error) {
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, window)
	defer cancel()
	if err := wait(ctx, window); err != nil {
		return "", err
	}
	schema, err := rollback.DBSchemaVersion(ctx, live)
	if err != nil {
		return "", err
	}
	if want.Schema > 0 && schema != want.Schema {
		return "", fmt.Errorf("database is at schema %d but the new release expects %d", schema, want.Schema)
	}
	detail := fmt.Sprintf("readyz ok with the reconcile loop running, schema %d at head", schema)
	if want.AgentsOnline == 0 {
		return detail, nil
	}
	for {
		n, cerr := store.CountOnlineNodes(ctx, live)
		if cerr == nil && n >= want.AgentsOnline {
			return fmt.Sprintf("%s, %d of %d agents reconnected", detail, n, want.AgentsOnline), nil
		}
		select {
		case <-ctx.Done():
			if n == 0 {
				if err := probeAgentListener(parent, listener); err != nil {
					return "", fmt.Errorf("none of %d agents reconnected and the server does not accept agent connections: %w", want.AgentsOnline, err)
				}
			}
			return detail, fmt.Errorf("%w: %d of %d within %s", selfupgrade.ErrAgentsMissing, n, want.AgentsOnline, window)
		case <-time.After(agentPollInterval):
		}
	}
}

// probeAgentListener gives the listener a few tries, so one lost connection does not undo a release.
func probeAgentListener(ctx context.Context, listener func(context.Context) error) error {
	var err error
	for try := range agentListenerTries {
		if try > 0 {
			time.Sleep(agentPollInterval)
		}
		tctx, cancel := context.WithTimeout(ctx, agentListenerTimeout)
		err = listener(tctx)
		cancel()
		if err == nil {
			return nil
		}
	}
	return err
}

var daemonReload = func(ctx context.Context) error {
	if out, err := exec.CommandContext(ctx, "systemctl", "daemon-reload").CombinedOutput(); err != nil {
		return fmt.Errorf("daemon-reload: %w: %s", err, string(bytes.TrimSpace(out)))
	}
	return nil
}

func restoreUnit(ctx context.Context, saved, live string) error {
	want, err := os.ReadFile(saved) //nolint:gosec // inside the restore point directory
	if err != nil {
		return fmt.Errorf("read saved unit file: %w", err)
	}
	have, rerr := os.ReadFile(live) //nolint:gosec // fixed systemd unit path
	if rerr == nil && bytes.Equal(have, want) {
		return nil
	}
	if rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		return fmt.Errorf("read live unit file: %w", rerr)
	}
	if rerr == nil && !strings.HasSuffix(saved, selfupgrade.UnitBackupSuffix) {
		if err := writeFileAtomic(saved+selfupgrade.UnitBackupSuffix, have, 0o600); err != nil {
			return fmt.Errorf("keep live unit file: %w", err)
		}
	}
	if err := writeFileAtomic(live, want, 0o644); err != nil {
		return fmt.Errorf("write unit file: %w", err)
	}
	return daemonReload(ctx)
}

// writeFileAtomic never leaves a truncated file behind, which systemd could not load.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

const restorePointUsage = `usage: sudo levelrail restore-point --id <restore point id> [flags]

Puts a pre-upgrade restore point back: the binary and unit file always, the
database only when the running one was migrated past the restore point (the
result says how many minutes of changes that discards). Refuses while an
upgrade is running. Run it on the host as root.

  --id ID             restore point to restore
  --initiator NAME    who asked, recorded in upgrade history
  --json              machine-readable result
  --stop-cmd / --start-cmd / --health-url   same meaning as for rollback
`

// warnRestorePoint says which containers the older release may remove, before anything is stopped.
// The same rule as RestoreFromPoint decides whether the database is replaced at all.
func warnRestorePoint(ctx context.Context, w io.Writer, currentSchema, pointSchema int, pointDB string) {
	if currentSchema >= 0 && currentSchema == pointSchema {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, localContainerListTimeout)
	defer cancel()
	printOrphanHint(w, countOrphanedContainers(ctx, pointDB))
}

// runRestorePoint implements "levelrail restore-point".
func runRestorePoint(ctx context.Context, args []string, dataDir string, stdout io.Writer) error {
	fs := flag.NewFlagSet("restore-point", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	f := selfUpgradeFlags{}
	var id string
	fs.StringVar(&id, "id", "", "")
	fs.StringVar(&f.initiator, "initiator", "", "")
	fs.BoolVar(&f.asJSON, "json", false, "")
	fs.StringVar(&f.stopCmd, "stop-cmd", "", "")
	fs.StringVar(&f.startCmd, "start-cmd", "", "")
	fs.StringVar(&f.healthURL, "health-url", "", "")
	if err := fs.Parse(args); err != nil || id == "" {
		_, _ = fmt.Fprint(stdout, restorePointUsage)
		return errors.New("invalid flags")
	}
	if f.initiator == "" {
		f.initiator = hostActor()
	}
	if !initiatorPattern.MatchString(f.initiator) {
		return errors.New("--initiator may only contain letters, digits and ._@:-")
	}
	exe, err := executablePath()
	if err != nil {
		return err
	}
	name := filepath.Base(exe)
	live := filepath.Join(dataDir, storeFilename)
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	healthBase := f.healthURL
	if healthBase == "" {
		healthBase = "http://" + dashboardDialAddr(serviceHTTPAddr(ctx, name))
	}
	journal := selfupgrade.NewJournal(dataDir)
	deps := selfUpgradeDeps(f, exe, name, dataDir, live, healthBase, journal, logger)
	wireSafetyNet(&deps, name, dataDir, live, healthBase, logger)

	points := selfupgrade.NewRestorePoints(dataDir)
	if pt, err := points.Get(id); err == nil && pt.HasBinary {
		current, err := deps.DBSchema(ctx)
		if err != nil {
			current = -1
		}
		warn := stdout
		if f.asJSON {
			warn = os.Stderr
		}
		warnRestorePoint(ctx, warn, current, pt.Schema, points.DBPath(pt.ID))
	}

	signal.Ignore(syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	attempt, rerr := selfupgrade.RestoreFromPoint(ctx, deps, points, id, newAttemptID(), f.initiator, version.Version)
	recordAttempt(ctx, live, journal, logger)
	if rerr == nil {
		recordRollbackHold(ctx, live, version.Version, attempt.ToVersion, logger)
	}
	if f.asJSON {
		_ = json.NewEncoder(stdout).Encode(attempt)
	} else {
		for _, s := range attempt.Steps {
			_, _ = fmt.Fprintf(stdout, "  [%s] %s %s\n", s.Status, s.Name, s.Detail)
		}
		_, _ = fmt.Fprintf(stdout, "%s: restore point %s (%s)\n", attempt.Outcome, id, attempt.ToVersion)
	}
	return rerr
}
