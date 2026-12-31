package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/buildernode"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/databackup"
	"github.com/glincker/levelrail/internal/vmruntime/guest"
	"github.com/glincker/levelrail/internal/vmruntime/lastlog"
	"github.com/glincker/levelrail/internal/vmruntime/leftovers"
	"github.com/glincker/levelrail/internal/vmruntime/restore"
	"github.com/glincker/levelrail/internal/vmruntime/upgradespace"
)

const (
	vmGuestRoot      = "/var/lib/levelrail"
	vmBackupPrefix   = "upgrade-backup-"
	vmBackupStamp    = "20060102T150405Z"
	vmRestoreSuffix  = ".restore"
	vmOldSuffix      = ".old"
	vmBackupKeep     = "keep"
	vmExportDataName = "vm-data.tar"
	vmExportSettings = "settings.json"
	vmRollbackGrace  = 2 * time.Minute
	vmExchangeWait   = 15 * time.Second
	vmFileMode       = 0o600

	vmUpgradeRunning        = "in_progress"
	vmUpgradeOK             = "ok"
	vmUpgradeRolledBack     = "rolled_back"
	vmUpgradeRollbackFailed = "rollback_failed"
)

// vmStreamer is an optional runner door that streams stdout without buffering it all.
type vmStreamer interface {
	Stream(ctx context.Context, w io.Writer, args ...string) error
}

func (e *vmEnv) stream(ctx context.Context, w io.Writer, args ...string) error {
	if s, ok := e.runner.(vmStreamer); ok {
		return s.Stream(ctx, w, args...)
	}
	out, err := e.runner.Run(ctx, args...)
	if err != nil {
		return err
	}
	_, err = w.Write(out)
	return err
}

func (e *vmEnv) requireRunning(ctx context.Context) error {
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst == nil {
		return errors.New("no VM found; run `" + vmProg() + " vm init`")
	}
	if inst.Status != "Running" {
		return errors.New("the VM is not running; run `" + vmProg() + " vm start`")
	}
	return nil
}

func (e *vmEnv) guestSh(ctx context.Context, args ...string) error {
	if e.stepTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.stepTimeout)
		defer cancel()
	}
	_, err := e.runner.Run(ctx, append([]string{"shell", vmInstance, "--"}, args...)...)
	return err
}

// export writes the guest data dir (which holds the control plane database) plus the host
// settings into one 0600 archive while the control plane is stopped, so the copy is consistent.
func (e *vmEnv) export(ctx context.Context, out, recipient string, stdout io.Writer) (err error) {
	ctx, release := bootSignals(ctx)
	defer release()
	// A second interrupt must not leave the control plane stopped.
	defer holdSignals()()
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = fmt.Errorf("interrupted; no archive was written: %w", err)
		}
	}()
	out, err = filepath.Abs(out)
	if err != nil {
		return err
	}
	if rel, rerr := filepath.Rel(e.limaDir(), out); rerr == nil && !strings.HasPrefix(rel, "..") {
		return errors.New("choose an export path outside the VM state directory")
	}
	var rec age.Recipient
	if recipient != "" {
		if rec, err = age.ParseX25519Recipient(strings.TrimSpace(recipient)); err != nil {
			// The parse error repeats the whole key, which can be thousands of characters.
			return errors.New("--encrypt supports only age X25519 public keys (age1...); post-quantum and other key types are not supported")
		}
	}
	settings, err := os.ReadFile(e.settingsPath) //nolint:gosec // per-user settings file
	if err != nil {
		return fmt.Errorf("read settings: %w", err)
	}
	if err = e.refuseUnfinishedImport(); err != nil {
		return err
	}
	if err = e.removeStaleStaging(); err != nil {
		return fmt.Errorf("remove leftovers of an earlier run: %w", err)
	}
	if err = e.requireRunning(ctx); err != nil {
		return err
	}
	var plan *databackup.Plan
	var inv databackup.Inventory
	if e.dataBackup != nil {
		if plan, inv, err = e.planData(ctx, out, stdout); err != nil {
			return err
		}
	}
	// O_EXCL refuses to overwrite and fixes the mode before any data lands.
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, vmFileMode) //nolint:gosec // user-chosen export path
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s already exists; export never overwrites", out)
		}
		return err
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(out) //nolint:gosec // operator-supplied output path
		}
	}()
	// Plain data is staged only in the private folder: the destination may be a shared or synced disk.
	if err = os.MkdirAll(e.dataDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(e.dataDir, ".vm-export-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }() //nolint:gosec // temp file we created
	sum := sha256.New()
	dst := io.Writer(io.MultiWriter(f, sum))
	var aw io.WriteCloser
	if rec != nil {
		if aw, err = age.Encrypt(dst, rec); err != nil {
			return err
		}
		dst = aw
	}
	tw := tar.NewWriter(dst)
	// The server's own data goes first, taken while the server is stopped.
	writeState := func(ctx context.Context) error {
		if err := e.tarGuestData(ctx, tmp, stdout); err != nil {
			return err
		}
		if err := putFile(tw, vmExportDataName, tmp); err != nil {
			return err
		}
		return putTar(tw, vmExportSettings, int64(len(settings)), bytes.NewReader(settings))
	}
	if plan != nil {
		e.exportPath = out
		err = e.copyData(ctx, *plan, &inv, tw, e.dataDir, writeState, stdout)
	} else {
		err = writeState(ctx)
	}
	if err != nil {
		return err
	}
	if err = tw.Close(); err != nil {
		return err
	}
	if aw != nil {
		if err = aw.Close(); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Exported to %s\nsha256: %s\n", out, hex.EncodeToString(sum.Sum(nil)))
	if plan == nil {
		_, _ = fmt.Fprintln(stdout, "App volumes and databases are NOT included; use --with-data to copy them too.")
	} else {
		_, _ = fmt.Fprintf(stdout, "Included %d volumes. Not included: %s.\n", len(inv.Volumes), strings.Join(inv.LeftOut, ", "))
	}
	if rec == nil {
		_, _ = fmt.Fprintln(stdout, "WARNING: the archive is NOT encrypted. It contains the control plane database and its credentials: keep it private (mode 0600) or re-run with --encrypt.")
	} else {
		_, _ = fmt.Fprintln(stdout, "The archive is encrypted to the given age key. Keep the matching private key safe; without it the archive cannot be read.")
	}
	return nil
}

func putTar(tw *tar.Writer, name string, size int64, r io.Reader) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: vmFileMode, Size: size, ModTime: time.Now().UTC()}); err != nil {
		return err
	}
	_, err := io.Copy(tw, r)
	return err
}

// tarGuestData streams the data dir with the control plane stopped, then restarts it.
func (e *vmEnv) tarGuestData(ctx context.Context, w, notice io.Writer) error {
	active := e.guestSh(ctx, "sudo", "systemctl", "is-active", "--quiet", vmGuestUnit) == nil
	if active {
		if err := e.guestSh(ctx, "sudo", "systemctl", "stop", vmGuestUnit); err != nil {
			// A cancelled stop may still have stopped the unit.
			if serr := e.restartControlPlane(ctx, notice); serr != nil {
				return fmt.Errorf("stop the control plane: %w; it did not restart: %w", err, serr)
			}
			return fmt.Errorf("stop the control plane: %w", err)
		}
	}
	terr := e.stream(ctx, w, "shell", vmInstance, "--", "sudo", "tar", "-C", vmGuestRoot, "-cf", "-", "data")
	if active {
		serr := e.restartControlPlane(ctx, notice)
		switch {
		case serr != nil && terr == nil:
			terr = fmt.Errorf("the export is complete but the control plane did not restart: %w", serr)
		case serr != nil:
			terr = fmt.Errorf("%w; the control plane did not restart: %w", terr, serr)
		}
	}
	return terr
}

// restartControlPlane runs even after an interrupt, bounded because further interrupts are held.
func (e *vmEnv) restartControlPlane(ctx context.Context, notice io.Writer) error {
	if ctx.Err() != nil {
		_, _ = fmt.Fprintln(notice, "restarting the control plane, please wait")
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), vmRollbackGrace)
	defer cancel()
	return e.guestSh(rctx, "sudo", "systemctl", "start", vmGuestUnit)
}

type vmDeletion struct {
	paths []string
	notes []string
}

func (e *vmEnv) deletionPlan(uninstall, keepCreds bool) vmDeletion {
	d := vmDeletion{paths: []string{e.instanceDir(), filepath.Join(e.dataDir, "levelrail.yaml"), e.settingsPath, vmruntime.ProxyPath(e.dataDir), vmruntime.CompanyCAPath(e.dataDir), restore.StatePath(e.dataDir), filepath.Join(e.dataDir, vmWatchOwner), filepath.Join(e.dataDir, vmWatchLog), filepath.Join(e.dataDir, vmControlPlaneDir), filepath.Join(e.dataDir, vmMemoryHistory), lastlog.Path(e.dataDir)}}
	d.paths = append(d.paths, vmruntime.LockPath(e.settingsPath))
	locks, _ := filepath.Glob(filepath.Join(e.dataDir, vmWatchLockPrefix+"*"))
	d.paths = append(d.paths, locks...)
	if uninstall {
		d.paths = append(d.paths, e.limaDir(), leftovers.ImageRecordPath(e.dataDir))
	}
	if uninstall || !keepCreds {
		d.paths = append(d.paths, e.adminPath())
	} else {
		d.notes = append(d.notes, "kept: "+e.adminPath()+" (first-admin credentials)")
	}
	if e.autostartOn() {
		d.notes = append(d.notes, "turns off: start at login; `"+vmProg()+" vm autostart on` turns it on again after `"+vmProg()+" vm init`")
	}
	d.notes = append(d.notes, "kept: any archive made by `vm export`")
	return d
}

func (e *vmEnv) printDeletion(w io.Writer, uninstall, keepCreds bool) {
	d := e.deletionPlan(uninstall, keepCreds)
	_, _ = fmt.Fprintln(w, "This will delete the VM named "+vmInstance+" with its disk, and these host paths:")
	for _, p := range d.paths {
		_, _ = fmt.Fprintln(w, "  delete: "+p)
	}
	for _, n := range d.notes {
		_, _ = fmt.Fprintln(w, "  "+n)
	}
}

// refuseForeignInstances stops an uninstall that would delete the Lima home with a VM in it that
// is not ours to delete. It reads the folder itself, so it works without Lima and fails closed.
func (e *vmEnv) refuseForeignInstances() error {
	dir := e.limaDir()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot list the VMs in %s, so nothing was deleted: %w", dir, err)
	}
	// Disks made with `limactl disk create` live here; this install never makes one.
	disks := filepath.Join(dir, "_disks")
	if made, err := os.ReadDir(disks); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot list %s, so nothing was deleted: %w", disks, err)
	} else if len(made) > 0 {
		return fmt.Errorf("there are Lima disks in %s, so nothing was deleted; move or delete them first", disks)
	}
	for _, d := range entries {
		name := d.Name()
		// Lima keeps its own settings in names starting with _ or a dot.
		if name == vmInstance || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("cannot check %s, so nothing was deleted: %w", filepath.Join(dir, name), err)
		}
		if !fi.IsDir() {
			continue
		}
		remove := "LIMA_HOME=" + shellQuote(dir) + " limactl delete --force " + name
		if e.runner == nil {
			remove = vmProg() + " vm lima install --yes` and then `" + remove
		}
		if name == buildernode.Instance {
			return fmt.Errorf("the build node of this Mac (%s) is in %s, so nothing was deleted; end lending with `%s builder logout`, then remove its VM with `%s`. Or delete that folder once nothing uses it", name, dir, cliProg, remove)
		}
		return fmt.Errorf("another VM, %q, is in %s, so nothing was deleted; remove it first with `%s`, or delete that folder once nothing uses it", name, dir, remove)
	}
	return nil
}

// refuseRunningWithoutLima is the check before deleting files that Lima can no longer stop.
func (e *vmEnv) refuseRunningWithoutLima(ctx context.Context) error {
	if e.processes == nil {
		return errors.New("no Lima was found and running processes cannot be listed, so nothing was deleted")
	}
	if _, err := e.staleHelperFiles(ctx); err != nil {
		return fmt.Errorf("no Lima was found and the VM may still be running, so nothing was deleted; restart this Mac and run this again: %w", err)
	}
	return nil
}

// reset deletes the VM and its host state; uninstall also removes the Lima home and credentials.
func (e *vmEnv) reset(ctx context.Context, uninstall, keepCreds bool, stdout io.Writer) error {
	e.printDeletion(stdout, uninstall, keepCreds)
	if uninstall {
		if err := e.refuseForeignInstances(); err != nil {
			return err
		}
	}
	if e.runner == nil {
		_, _ = fmt.Fprintln(stdout, "No Lima was found, so only the files are removed.")
		if err := e.refuseRunningWithoutLima(ctx); err != nil {
			return err
		}
	} else if err := e.deleteInstance(ctx); err != nil {
		return err
	}
	// The VM is gone, so one stuck path must not leave the rest behind.
	var left []error
	for _, p := range e.deletionPlan(uninstall, keepCreds).paths {
		// Looked at again: another command may have made a VM there while ours was being stopped.
		if uninstall && p == e.limaDir() {
			if err := e.refuseForeignInstances(); err != nil {
				left = append(left, fmt.Errorf("the Lima home was kept: %w", err))
				continue
			}
		}
		if err := os.RemoveAll(p); err != nil {
			left = append(left, fmt.Errorf("%s: %w", p, err))
		}
	}
	e.removeDockerContext(ctx, stdout)
	if removed, err := e.removeAutostart(); err != nil {
		left = append(left, fmt.Errorf("the login item: %w", err))
	} else if removed {
		_, _ = fmt.Fprintln(stdout, "Removed the login item.")
	}
	if uninstall {
		// Only an empty data dir goes; a pinned limactl or an export in it stays.
		_ = os.Remove(vmruntime.LifecyclePath(e.dataDir))
		_ = os.Remove(e.dataDir)
		e.printLeftovers(stdout)
	}
	if len(left) > 0 {
		return fmt.Errorf("the VM is deleted, but these were not removed:\n%w", errors.Join(left...))
	}
	_, _ = fmt.Fprintln(stdout, "Done.")
	return nil
}

func (e *vmEnv) deleteInstance(ctx context.Context) error {
	inst, err := e.instance(ctx)
	if err != nil || inst == nil {
		return err
	}
	// After a power cut a saved pid can be another program's, which a forced delete would kill.
	if inst.Status == vmStatusBroken && e.processes != nil {
		stale, err := e.staleHelperFiles(ctx)
		if err != nil {
			return fmt.Errorf("the VM is reported broken and nothing was deleted: %w", err)
		}
		for _, f := range stale {
			if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	if inst.Status == "Running" {
		if _, err := e.runner.Run(ctx, "stop", "--force", vmInstance); err != nil {
			return err
		}
	}
	_, err = e.runner.Run(ctx, "delete", "--force", vmInstance)
	return err
}

// guestChange is one guest file the upgrade rewrites.
type guestChange struct {
	path, mode string
	content    string
}

// reprovision rewrites the unit and egress files that differ and reports what changed.
func (e *vmEnv) reprovision(ctx context.Context, s vmruntime.Settings) (egress, units bool, err error) {
	ls := s.ToLima()
	// The check must expect what runs now. Pending changes come with the next start.
	ls.Guest.Network = guest.Network{Allowed: openPairs(s)}
	files, err := guest.Files(ls.Guest, vmSidecar(s))
	if err != nil {
		return false, false, err
	}
	keep := map[string]bool{
		guest.EgressRulesPath: true, guest.CheckScriptPath: true,
		"/etc/systemd/system/" + guest.IsolationUnit: true, "/etc/systemd/system/" + guest.CheckUnit: true,
		"/etc/systemd/system/" + vmGuestUnit: true, "/etc/systemd/system/" + guest.RecheckTimer: true,
		guest.ClockDropinPath: true,
	}
	tmp, err := os.MkdirTemp("", "lr-upgrade-ec9ce6306f76-*")
	if err != nil {
		return false, false, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	for i, f := range files {
		if !keep[f.Path] {
			continue
		}
		want := f.Content
		if !strings.HasSuffix(want, "\n") {
			want += "\n"
		}
		if cur, rerr := e.guestRead(ctx, f.Path); rerr == nil && string(cur) == want {
			continue
		}
		src := filepath.Join(tmp, fmt.Sprintf("f%d", i))
		if err := os.WriteFile(src, []byte(want), vmFileMode); err != nil {
			return egress, units, err
		}
		guestTmp := fmt.Sprintf("/tmp/lr-upgrade-%d", i)
		// Set before the install, which may replace the rules and still report an error.
		egress = egress || f.Path == guest.EgressRulesPath
		for _, a := range [][]string{
			{"copy", src, vmInstance + ":" + guestTmp},
			{"shell", vmInstance, "--", "sudo", "install", "-D", "-m", f.Mode, guestTmp, f.Path},
			{"shell", vmInstance, "--", "rm", "-f", guestTmp},
		} {
			if _, err := e.runner.Run(ctx, a...); err != nil {
				return egress, units, err
			}
		}
		units = true
	}
	return egress, units, nil
}

// upgrade swaps the guest control plane behind a health gate and rolls back on failure.
func (e *vmEnv) upgrade(ctx context.Context, bin, tag string, stdout io.Writer, lookupEnv vmruntime.Lookup) (err error) {
	ctx, release := bootSignals(ctx)
	defer release()
	// A second interrupt must not kill the process in the middle of a rollback.
	defer holdSignals()()
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = fmt.Errorf("interrupted; %w", err)
		}
	}()
	if tag != "" {
		if bin != "" {
			return errors.New("use either --version or --control-plane-bin, not both")
		}
		if _, ok := parseSkewVersion(tag); !ok || !selfupgrade.ValidTag(tag) {
			return fmt.Errorf("%q is not a release tag such as v1.2.3, nothing was changed", tag)
		}
	}
	if _, released := releaseTag(); bin == "" && tag == "" && !released {
		return errors.New("--control-plane-bin PATH is required (a linux build)")
	}
	if err := e.refuseUnfinishedImport(); err != nil {
		return err
	}
	if bin != "" {
		if fi, err := os.Stat(bin); err != nil || fi.IsDir() { //nolint:gosec // operator-chosen path
			return fmt.Errorf("control plane binary %s is not readable", bin)
		}
	}
	if err := e.checkLimaHome(); err != nil {
		return err
	}
	s, err := e.load()
	if err != nil {
		return err
	}
	if s.Rebuilt {
		return errors.New("the settings were rebuilt, so nothing was changed; run `" + cliProg + " vm restart` first, which keeps the old upgrade backups")
	}
	if b := s.UpgradeBackup; upgradeUnfinished(b) {
		return fmt.Errorf("the last upgrade did not finish (%s), so nothing was changed: its backup %s in the guest may be the only good copy. Run `%s vm recover` to see both ways out", b.Result, b.Path, cliProg)
	}
	if e.stepTimeout, err = guestStepTimeout(lookupEnv); err != nil {
		return err
	}
	timeout, err := s.UpgradeTimeout(lookupEnv)
	if err != nil {
		return err
	}
	if err := e.requireRunning(ctx); err != nil {
		return err
	}
	l, err := e.limits(lookupEnv)
	if err != nil {
		return err
	}
	if err := e.adoptShares(&s, l); err != nil {
		return err
	}
	if slices.Contains(s.Pending(), "shares") {
		return errors.New("shared folders changed since the last start; run `" + cliProg + " vm restart` first")
	}
	if p := s.Pending(); slices.Contains(p, "docker-socket") || slices.Contains(p, "isolation-recheck") {
		return errors.New("host Docker access settings changed since the last start; run `" + cliProg + " vm restart` first")
	}
	if s.Applied == nil || (s.Applied.Network != nil && s.Applied.Network.Unconfirmed) {
		return errors.New("it is not certain which private hosts the running VM can reach; run `" + cliProg + " vm restart` first")
	}
	yaml, err := e.render(s, l)
	if err != nil {
		return err
	}
	if err := e.checkDowngrade(ctx, bin, tag); err != nil {
		return err
	}
	// Before anything is touched or downloaded: a full disk would fail the backup with the server stopped.
	if err := upgradespace.Check(ctx, e.guestRunner, vmGuestData, vmGuestBin, lookupEnv); err != nil {
		return err
	}
	fetchedNow := bin == ""
	if fetchedNow {
		// Before the guest is touched, so a bad download changes nothing.
		fetched, cleanup, ferr := e.fetchControlPlane(ctx, tag, lookupEnv, stdout)
		if ferr != nil {
			return ferr
		}
		defer cleanup()
		bin = fetched
	}
	if err := os.MkdirAll(e.instanceDir(), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(e.instanceDir(), "lima.yaml"), yaml, vmFileMode); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, "Updating the guest unit and egress rules...")
	// An interrupt must not leave the guest half provisioned; it is honoured right after.
	pctx := context.WithoutCancel(ctx)
	egress, units, err := e.reprovision(pctx, s)
	// Rewritten rules must be proven on every failure, an unproven guest is stopped.
	unproven := egress
	defer func() {
		if err == nil || !unproven {
			return
		}
		if cerr := e.recheckIsolation(context.WithoutCancel(ctx)); cerr != nil {
			e.failClosed(ctx)
			err = fmt.Errorf("%w; the isolation check did not pass, so the VM was stopped: %w", err, cerr)
		}
	}()
	if err != nil {
		return err
	}
	if units {
		if err := e.guestSh(pctx, "sudo", "systemctl", "daemon-reload"); err != nil {
			return err
		}
		// Best effort: an image without this daemon must still upgrade.
		_ = e.guestSh(pctx, "sudo", "systemctl", "try-restart", guest.ClockService)
	}
	if egress {
		if err := e.guestSh(pctx, "sudo", "systemctl", "restart", guest.IsolationUnit); err != nil {
			return err
		}
		// Fresh rules allow no private host, so the running list is loaded again.
		if a := s.Applied; a != nil && a.Network != nil && len(a.Network.Pairs())+len(a.Network.Revoked) > 0 {
			if err := e.pushAllowed(pctx, s, a.Network.Hosts, a.Network.ProxyPairs, nil); err != nil {
				return fmt.Errorf("restore access to the private hosts: %w", err)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("the control plane was not touched: %w", err)
	}
	stamp := time.Now().UTC().Format(vmBackupStamp)
	backup := vmGuestRoot + "/" + vmBackupPrefix + stamp
	hadBin, err := e.guestTest(ctx, "-x", vmGuestBin)
	if err != nil {
		return fmt.Errorf("the control plane was not touched: %w", err)
	}
	_, _ = fmt.Fprintf(stdout, "Stopping the control plane and backing up to %s ...\n", backup)
	if err := e.guestSh(ctx, "sudo", "systemctl", "stop", vmGuestUnit); err != nil {
		_ = e.guestSh(context.WithoutCancel(ctx), "sudo", "systemctl", "start", vmGuestUnit)
		return err
	}
	steps := [][]string{{"sudo", "install", "-d", "-m", "0700", backup}, {"sudo", "cp", "-a", vmGuestData, backup + "/data"}}
	if hadBin {
		steps = append(steps, []string{"sudo", "cp", "-a", vmGuestBin, backup + "/levelrail.bin"})
	}
	for _, a := range steps {
		if err := e.guestSh(ctx, a...); err != nil {
			// The partial copy goes; it was never recorded as a backup.
			_ = e.guestSh(context.WithoutCancel(ctx), "sudo", "rm", "-rf", backup)
			_ = e.guestSh(context.WithoutCancel(ctx), "sudo", "systemctl", "start", vmGuestUnit)
			return fmt.Errorf("backup failed, nothing changed: %w", err)
		}
	}
	rec := &vmruntime.UpgradeBackup{Path: backup, At: time.Now().UTC().Format(time.RFC3339), Result: vmUpgradeRunning}
	// Recorded before the swap, so a killed run never looks like a finished one.
	if err := e.recordUpgrade(rec); err != nil {
		_ = e.guestSh(context.WithoutCancel(ctx), "sudo", "systemctl", "start", vmGuestUnit)
		return fmt.Errorf("record the backup, the control plane was not replaced: %w", err)
	}
	// Unknown while the swap is unproven; set again below once the outcome is.
	_ = e.setServerVersion("")
	gateErr := e.swapAndGate(ctx, s, bin, timeout, stdout)
	if gateErr == nil {
		rec.Result = vmUpgradeOK
		if err := e.recordUpgrade(rec); err != nil {
			return err
		}
		if tag != "" {
			_ = e.setServerVersion(tag)
		} else {
			_ = e.noteServerVersion(bin, fetchedNow)
		}
		_ = e.guestSh(ctx, "sudo", "find", vmGuestRoot, "-maxdepth", "1", "-name", vmBackupPrefix+"*", "!", "-name", vmBackupPrefix+stamp, "!", "-exec", "test", "-e", "{}/"+vmBackupKeep, ";", "-exec", "rm", "-rf", "{}", "+")
		_, _ = fmt.Fprintf(stdout, "Upgraded. Backup kept at %s in the guest.\n", backup)
		return nil
	}
	rbErr := e.rollback(context.WithoutCancel(ctx), s, rec, hadBin, stdout)
	rec.Result = vmUpgradeRolledBack
	if rbErr != nil {
		rec.Result = vmUpgradeRollbackFailed
		// Best effort here, recover marks it again before touching the record.
		_ = e.markBackupKept(context.WithoutCancel(ctx), backup)
	}
	_ = e.recordUpgrade(rec)
	if rbErr == nil {
		_ = e.setServerVersion(s.ServerVersion)
	}
	if rbErr != nil {
		return fmt.Errorf("upgrade failed (%w) and the rollback also failed (%w); backup is at %s", gateErr, rbErr, backup)
	}
	if ctx.Err() != nil {
		if !errors.Is(gateErr, errIsolation) {
			return fmt.Errorf("upgrade was rolled back: %w", gateErr)
		}
		// The check never finished, so it runs again before the VM is left running.
		unproven = false
		if cerr := e.recheckIsolation(context.WithoutCancel(ctx)); cerr != nil {
			e.failClosed(context.WithoutCancel(ctx))
			return fmt.Errorf("upgrade was rolled back, and the VM was stopped: %w", cerr)
		}
		return fmt.Errorf("upgrade was rolled back: %w", context.Canceled)
	}
	if errors.Is(gateErr, errIsolation) {
		// An unsafe guest must not keep running, even on the old version.
		unproven = false
		e.failClosed(ctx)
		return fmt.Errorf("upgrade failed and was rolled back, and the VM was stopped: %w", gateErr)
	}
	return fmt.Errorf("upgrade failed and was rolled back: %w", gateErr)
}

// markBackupKept stops later upgrades from pruning a backup that may be the only good copy.
func (e *vmEnv) markBackupKept(ctx context.Context, path string) error {
	if !strings.HasPrefix(path, vmGuestRoot+"/"+vmBackupPrefix) {
		return nil
	}
	return e.guestSh(ctx, "sudo", "sh", "-c", `if test -d "$1"; then touch "$1/$2"; fi`, "sh", path, vmBackupKeep)
}

func (e *vmEnv) recordUpgrade(rec *vmruntime.UpgradeBackup) error {
	return e.updateSettings(func(cur *vmruntime.Settings) { cur.UpgradeBackup = rec })
}

var errIsolation = errors.New("isolation check failed after the upgrade")

func (e *vmEnv) swapAndGate(ctx context.Context, s vmruntime.Settings, bin string, timeout time.Duration, stdout io.Writer) error {
	deadline := time.Now().Add(timeout)
	gctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	for _, a := range [][]string{
		{"copy", bin, vmInstance + ":/tmp/levelrail-cp"},
		{"shell", vmInstance, "--", "sudo", "install", "-m", "0755", "/tmp/levelrail-cp", vmGuestBin},
		{"shell", vmInstance, "--", "sudo", "systemctl", "start", vmGuestUnit},
	} {
		if _, err := e.runner.Run(gctx, a...); err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintf(stdout, "Waiting up to %s for the control plane...\n", timeout)
	if err := e.waitDashboard(gctx, s.DashboardPort, deadline); err != nil {
		return err
	}
	// A fresh self-check, so a pass from before the upgrade never counts.
	if err := e.guestSh(gctx, "sudo", "systemctl", "restart", guest.CheckUnit); err != nil {
		return err
	}
	if err := e.waitIsolation(gctx, deadline); err != nil {
		return fmt.Errorf("%w: %w", errIsolation, err)
	}
	return nil
}

func (e *vmEnv) recheckIsolation(ctx context.Context) error {
	deadline := time.Now().Add(vmRollbackGrace)
	cctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if err := e.guestSh(cctx, "sudo", "systemctl", "restart", guest.CheckUnit); err != nil {
		return err
	}
	return e.waitIsolation(cctx, deadline)
}

// rollback puts the backup of rec back. Nothing running is touched until a whole copy of the data
// sits next to it, and the live data is renamed, not removed, until the old version answers.
func (e *vmEnv) rollback(ctx context.Context, s vmruntime.Settings, rec *vmruntime.UpgradeBackup, hadBin bool, stdout io.Writer) error {
	_, _ = fmt.Fprintln(stdout, "Rolling back to the previous version...")
	restore, old := vmGuestData+vmRestoreSuffix, vmGuestData+vmOldSuffix
	for _, a := range [][]string{{"sudo", "rm", "-rf", restore}, {"sudo", "cp", "-a", rec.Path + "/data", restore}} {
		if err := e.guestSh(ctx, a...); err != nil {
			_ = e.guestSh(ctx, "sudo", "rm", "-rf", restore)
			return fmt.Errorf("copy the backup, the running version was not touched: %w", err)
		}
	}
	rec.RestoreStarted = true
	if err := e.recordUpgrade(rec); err != nil {
		return err
	}
	steps := [][]string{{"sudo", "systemctl", "stop", vmGuestUnit}}
	if hadBin {
		steps = append(steps, []string{"sudo", "install", "-m", "0755", rec.Path + "/levelrail.bin", vmGuestBin})
	}
	steps = append(steps,
		// A retry with no live data keeps the copy set aside by the earlier attempt.
		[]string{"sudo", "sh", "-c", `if test -d "$1"; then rm -rf "$2" && mv "$1" "$2"; fi`, "sh", vmGuestData, old},
		[]string{"sudo", "mv", restore, vmGuestData},
		[]string{"sudo", "systemctl", "start", vmGuestUnit},
	)
	for _, a := range steps {
		if err := e.guestSh(ctx, a...); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(vmRollbackGrace)
	rctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if err := e.waitDashboard(rctx, s.DashboardPort, deadline); err != nil {
		return err
	}
	rec.RestoreStarted = false
	_ = e.guestSh(ctx, "sudo", "rm", "-rf", old)
	return nil
}

// token serves the tray app: --check tests the guest token file, --exchange trades it for a
// session cookie. The token itself is never printed.
func (e *vmEnv) token(ctx context.Context, f vmFlags, stdout io.Writer) error {
	switch {
	case f.check == f.exchange:
		return errors.New("choose exactly one of --check or --exchange; the token is never printed")
	case f.check:
		if !vmruntime.TokenExists(ctx, e.runner) {
			return errors.New("the desktop token file does not exist yet")
		}
		return nil
	}
	if f.cookieJar == "" {
		return errors.New("--exchange needs --cookie-jar PATH")
	}
	s, err := e.load()
	if err != nil {
		return err
	}
	cookie, exp, err := e.desktopSession(ctx, s.DashboardPort, e.isRunning(ctx))
	if err != nil {
		return err
	}
	if err := writeCookieJar(f.cookieJar, cookie); err != nil {
		return err
	}
	if f.jsonOut {
		_, _ = fmt.Fprintf(stdout, "{\"expires_at\":%q}\n", exp)
		return nil
	}
	_, _ = fmt.Fprintf(stdout, "expires_at: %s\n", exp)
	return nil
}

// desktopSession trades the guest token for a session, only while the dashboard port is safe.
func (e *vmEnv) desktopSession(ctx context.Context, port int, running bool) (*http.Cookie, string, error) {
	// The saved cookie is for the *.localhost name, so it must not be handed to a [::1] squatter.
	if why := e.loopbackBlock(ctx, port, running); why != "" {
		return nil, "", errors.New(why)
	}
	tok, err := vmruntime.ReadToken(ctx, e.runner)
	if err != nil {
		return nil, "", err
	}
	client := &http.Client{Timeout: vmExchangeWait, Transport: apiclient.UserAgentTransport(nil, cliUserAgent()), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return vmruntime.Exchange(ctx, client, port, tok)
}

// writeCookieJar writes a curl-style cookie file, mode 0600, atomically.
func writeCookieJar(path string, c *http.Cookie) error {
	if strings.ContainsAny(c.Value, "\t\r\n") {
		return errors.New("unexpected cookie value")
	}
	exp := int64(0)
	if !c.Expires.IsZero() {
		exp = c.Expires.Unix()
	}
	line := fmt.Sprintf("#HttpOnly_%s\tFALSE\t%s\t%s\t%d\t%s\t%s\n", vmruntime.DashboardHost, c.Path, "FALSE", exp, c.Name, c.Value)
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cookie-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(vmFileMode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString("# Netscape HTTP Cookie File\n" + line); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// beginOperation takes the cross process lifecycle lock, so a second command never interrupts a first.
func (e *vmEnv) beginOperation(name string) (func(), error) {
	release, err := vmruntime.BeginOperation(vmruntime.LifecyclePath(e.dataDir), name)
	var busy *vmruntime.BusyError
	if errors.As(err, &busy) {
		return nil, fmt.Errorf("%w. Nothing was changed: wait for it to finish, or force a stop with `"+cliProg+" vm stop --force`", err)
	}
	if err != nil {
		return nil, err
	}
	// Every start holds this lock, so a marker found on taking it was left by a killed one.
	if s, lerr := e.load(); lerr == nil && s.StartingUntil != "" {
		e.clearStarting()
	}
	return release, nil
}

func (e *vmEnv) exclusive(name string, fn func() error) error {
	release, err := e.beginOperation(name)
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

// stopCommand refuses to interrupt another operation unless the user forces it.
func (e *vmEnv) stopCommand(ctx context.Context, force bool, stdout io.Writer) error {
	release, err := e.beginOperation("stop")
	var busy *vmruntime.BusyError
	switch {
	case err == nil:
		defer release()
	case force && errors.As(err, &busy):
		_, _ = fmt.Fprintf(stdout, "Forcing a stop while %s is in progress. That command will fail.\n", busy.Op.Name)
	default:
		return err
	}
	return e.halt(ctx, force, stdout)
}

// halt stops the VM; the caller holds the lifecycle lock or was told to force past it.
func (e *vmEnv) halt(ctx context.Context, force bool, stdout io.Writer) error {
	if !force {
		return e.stop(ctx, stdout)
	}
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst == nil {
		return errors.New("no VM found; there is nothing to stop")
	}
	if _, err := e.runner.Run(ctx, "stop", "--force", vmInstance); err != nil {
		return err
	}
	e.endWatch()
	_, _ = fmt.Fprintln(stdout, "Stopped.")
	return nil
}

// holdFor reports work in progress instead of a broken or openable VM.
func (r *vmStatusReport) holdFor(op vmruntime.Operation, s vmruntime.Settings, inStart bool) {
	r.DashboardURL, r.DashboardBlocked = "", ""
	r.Operation, r.OperationSince = op.Name, op.Since
	if inStart {
		r.StartingUntil = s.StartingUntil
		if r.Operation == "" {
			r.Operation = "start"
		}
	}
}

func writeEarlyStatus(stdout io.Writer, jsonOut bool, op vmruntime.Operation) error {
	r := vmStatusReport{State: "not created", Operation: op.Name, OperationSince: op.Since, Forwards: []string{}, Shares: []string{}, Pending: []string{}}
	if jsonOut {
		return writeJSONValue(stdout, r)
	}
	_, err := fmt.Fprintf(stdout, "State:      not created (%s in progress)\n", op.Name)
	return err
}

// printLeftovers names what uninstall keeps on this Mac and how to remove each.
func (e *vmEnv) printLeftovers(w io.Writer) {
	var lines []string
	add := func(path, what string) {
		if _, err := os.Stat(path); err == nil {
			lines = append(lines, fmt.Sprintf("  %s (%s): rm -rf %s", path, what, shellQuote(path)))
		}
	}
	add(filepath.Join(e.homeDir, "Library", "Caches", "lima"), "downloaded guest images, shared with any other Lima VM")
	add(filepath.Join(e.dataDir, "limactl-dist"), "the downloaded Lima")
	if _, err := apiclient.ReadCredentialsFile(vmProg(), apiclient.LocalProfile); err == nil {
		lines = append(lines, fmt.Sprintf("  profile %q with its sign in: %s profile remove %s", apiclient.LocalProfile, vmProg(), apiclient.LocalProfile))
	}
	if len(lines) > 0 {
		_, _ = fmt.Fprintln(w, "Kept on this Mac:\n"+strings.Join(lines, "\n"))
	}
}
