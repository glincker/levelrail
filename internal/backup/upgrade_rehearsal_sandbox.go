package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/upgraderehearsal"
)

const (
	rehearsalDumpPattern = "rehearsal-dump-*.sql"
	// rehearsalPassword is the fixed password scratchEnv gives a throwaway server.
	rehearsalPassword = "drill"
)

// rehearsalSandbox rehearses on drill scratch containers: no network, capped resources, and
// labelled so the drill orphan sweep removes what a crash leaves. It only knows the source's
// database name, never its container or volume.
type rehearsalSandbox struct {
	drills   *DrillRunner
	database string
	workDir  string
	// inventory is what the restored copy held before the upgrade.
	inventory string
}

var _ upgraderehearsal.Sandbox = (*rehearsalSandbox)(nil)

// rehearsalRuntime lets the major upgrade checks run on a runtime that never removes volumes by name.
type rehearsalRuntime struct{ docker.Runtime }

func (rehearsalRuntime) RemoveVolume(context.Context, string) error {
	// ref: 90daf9c05a85
	return errors.New("a rehearsal owns no named volumes")
}

func rehearsalContainer(c upgraderehearsal.Copy) string { return drillScratchPrefix + c.Name }

// rehearsalError keeps rows quoted in a command's stderr out of the record.
func rehearsalError(step string, err error) error {
	return fmt.Errorf("%s: %s", step, FailureText(err))
}

// Create starts an empty throwaway server on the source's version.
func (s *rehearsalSandbox) Create(ctx context.Context, c upgraderehearsal.Copy) error {
	return s.start(ctx, c, c.Version)
}

func (s *rehearsalSandbox) start(ctx context.Context, c upgraderehearsal.Copy, version string) error {
	spec := s.drills.scratchSpec(rehearsalContainer(c), c.Engine, version, s.database)
	s.drills.hardenScratch(&spec)
	id, err := s.drills.Runtime.Create(ctx, spec)
	if err != nil {
		return fmt.Errorf("create the throwaway %s %s server: %w", c.Engine, version, err)
	}
	if err := s.drills.Runtime.Start(ctx, id); err != nil {
		return fmt.Errorf("start the throwaway %s %s server: %w", c.Engine, version, err)
	}
	return nil
}

// Restore loads the backup into the copy and checks it against the recorded checksum.
func (s *rehearsalSandbox) Restore(ctx context.Context, c upgraderehearsal.Copy, bh store.BackupHistory) error {
	dest, err := resolveCopyDestination(ctx, s.drills.Store, s.drills.Secrets, bh.TargetID)
	if err != nil {
		return err
	}
	return s.drills.loadScratch(ctx, c.Engine, rehearsalContainer(c), dest, bh)
}

func (s *rehearsalSandbox) checks() *MajorUpgradeRunner {
	return &MajorUpgradeRunner{Runtime: rehearsalRuntime{s.drills.Runtime}}
}

func (s *rehearsalSandbox) contents(ctx context.Context, c upgraderehearsal.Copy) (string, error) {
	if database.IsMySQLFamily(c.Engine) {
		return LogicalInventory(ctx, s.drills.Runtime, c.Engine, rehearsalContainer(c))
	}
	return s.checks().tableCounts(ctx, rehearsalContainer(c))
}

// Upgrade dumps the copy, replaces it with a server on toVersion and loads the dump.
func (s *rehearsalSandbox) Upgrade(ctx context.Context, c upgraderehearsal.Copy, toVersion string) (err error) {
	if s.inventory, err = s.contents(ctx, c); err != nil {
		return rehearsalError("inspect the restored copy", err)
	}
	dir := rehearsalDir(s.workDir)
	if err := checkDiskSpace(dir); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, rehearsalDumpPattern)
	if err != nil {
		return fmt.Errorf("create dump file: %w", err)
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}()
	rc, err := (&ContainerDumper{Runtime: s.drills.Runtime}).Dump(ctx, c.Engine, rehearsalContainer(c))
	if err != nil {
		return rehearsalError("dump the copy", err)
	}
	defer func() { _ = rc.Close() }()
	if _, err := io.Copy(f, rc); err != nil {
		return rehearsalError("dump the copy", err)
	}
	complete := dumpIsComplete
	if database.IsMySQLFamily(c.Engine) {
		complete = mysqlDumpIsComplete
	}
	if err := complete(f); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind dump: %w", err)
	}
	if err := s.Destroy(ctx, c); err != nil {
		return fmt.Errorf("remove the old version server: %w", err)
	}
	if err := s.start(ctx, c, toVersion); err != nil {
		return err
	}
	if err := s.drills.DBRestorer.Restore(ctx, c.Engine, rehearsalContainer(c), f); err != nil {
		return rehearsalError("load the dump into version "+toVersion, err)
	}
	return nil
}

// Verify checks the copy serves the new version with the same contents.
func (s *rehearsalSandbox) Verify(ctx context.Context, c upgraderehearsal.Copy, toVersion string) error {
	checks, name := s.checks(), rehearsalContainer(c)
	if database.IsMySQLFamily(c.Engine) {
		if err := checks.checkMySQLSeries(ctx, name, rehearsalPassword, toVersion); err != nil {
			return rehearsalError("check the new version", err)
		}
	} else {
		out, err := checks.execSQL(ctx, name, "SHOW server_version_num;")
		if err != nil {
			return rehearsalError("read server version", err)
		}
		num, perr := strconv.Atoi(strings.TrimSpace(out))
		want, _ := strconv.Atoi(majorLabel(toVersion))
		if perr != nil || num/10000 != want {
			return fmt.Errorf("the copy reports version %q, expected major %d", strings.TrimSpace(out), want)
		}
	}
	got, err := s.contents(ctx, c)
	if err != nil {
		return rehearsalError("inspect the upgraded copy", err)
	}
	if database.IsMySQLFamily(c.Engine) {
		return CompareInventory(c.Engine, s.inventory, got)
	}
	if got != s.inventory {
		return errors.New("row counts differ after the upgrade")
	}
	return nil
}

// Destroy removes the copy and its anonymous volumes, succeeding when there is none.
func (s *rehearsalSandbox) Destroy(ctx context.Context, c upgraderehearsal.Copy) error {
	state, err := s.drills.Runtime.InspectByName(ctx, rehearsalContainer(c))
	if err != nil {
		return fmt.Errorf("inspect the throwaway server: %w", err)
	}
	if state == nil {
		return nil
	}
	return removeScratch(ctx, s.drills.Runtime, state.ID)
}

// rehearsalDir is where dumps are written, swept and space checked.
func rehearsalDir(workDir string) string {
	if dir := resolveWorkDir(workDir); dir != "" {
		return dir
	}
	return os.TempDir()
}

// sweepRehearsalDumps removes dump files a crashed rehearsal left. Containers are covered by SweepOrphans.
func sweepRehearsalDumps(workDir string) {
	left, _ := filepath.Glob(filepath.Join(rehearsalDir(workDir), rehearsalDumpPattern))
	for _, path := range left {
		_ = os.Remove(path)
	}
}
