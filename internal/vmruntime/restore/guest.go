package restore

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime/databackup"
)

const (
	incomingRoot = "/var/tmp"
	// The new data is unpacked beside the live data, so the swap is a rename.
	workPrefix   = "import-"
	backupPrefix = "replaced-"
	holdName     = "hold-import" // must not start with workPrefix, which CleanStale removes
)

// Guest is what the restore needs from the VM.
type Guest struct {
	// Run runs argv as root; User runs it as the login user, who owns the upload folder.
	Run  databackup.Runner
	User databackup.Runner
	// Copy uploads a Mac file to a guest path.
	Copy func(ctx context.Context, hostPath, guestPath string) error
	// Healthy waits for the server to answer.
	Healthy func(context.Context) error
	// Isolated re-runs the guest's network isolation check; FailClosed stops the VM.
	Isolated   func(context.Context) error
	FailClosed func(context.Context)
	// Record durably saves where the swap is, so a killed CLI can be undone; nil clears it.
	Record func(*State) error

	Root, DataDir, Unit string // the server's guest folder, data folder and service
	UndoTimeout         time.Duration
}

// Target is one folder that will be replaced.
type Target struct {
	Label  string
	Live   string
	Create string // volume to create first, empty when it exists
	tar    string
	sub    string // folder inside the unpacked tar that becomes Live
}

// Plan is a restore that changed nothing yet.
type Plan struct {
	g        Guest
	targets  []Target
	work     string // unpack folder
	Backup   string // where the replaced data is kept
	incoming string
}

// Targets lists what will be replaced, for the confirmation.
func (p *Plan) Targets() []Target { return p.targets }

// NewPlan checks space and volumes. It changes nothing.
func (g Guest) NewPlan(ctx context.Context, s Staged, stamp string) (*Plan, error) {
	// ref: fd172be60250
	free, err := freeBytes(ctx, g.Run, g.Root)
	if err != nil {
		return nil, fmt.Errorf("measure free space: %w", err)
	}
	// The upload and the unpacked copy exist together.
	if need := 2 * s.Total(); free < need {
		return nil, fmt.Errorf("the restore needs %s free in the VM and there are %s; grow the disk with `vm set disk`", gibText(need), gibText(free))
	}
	inv, err := databackup.List(ctx, g.Run)
	if err != nil {
		return nil, err
	}
	p := &Plan{g: g, work: path.Join(g.Root, workPrefix+stamp), Backup: path.Join(g.Root, backupPrefix+stamp), incoming: path.Join(incomingRoot, workPrefix+stamp)}
	p.targets = []Target{{Label: "server data (apps list, settings, secrets, accounts)", Live: g.DataDir, tar: s.DataTar, sub: dataRoot}}
	names, err := g.Run(ctx, "docker", "volume", "ls", "--quiet")
	if err != nil {
		return nil, err
	}
	exists := strings.Fields(string(names))
	for _, v := range s.Volumes {
		t := Target{Label: inv.VolumeLabel(v.Name), tar: v.Tar}
		i := slices.IndexFunc(inv.Volumes, func(x databackup.Volume) bool { return x.Name == v.Name })
		switch {
		case i >= 0:
			t.Live = inv.Volumes[i].Mountpoint
		case slices.Contains(exists, v.Name):
			return nil, fmt.Errorf("volume %s is stored outside the VM disk here, so it is not replaced; nothing was changed", v.Name)
		default:
			t.Create = v.Name
			t.Label += " (new)"
		}
		p.targets = append(p.targets, t)
	}
	return p, nil
}

func freeBytes(ctx context.Context, run databackup.Runner, dir string) (int64, error) {
	out, err := run(ctx, "df", "-B1", "--output=avail", "--", dir)
	if err != nil {
		return 0, err
	}
	f := strings.Fields(string(out))
	if len(f) == 0 {
		return 0, errors.New("df printed nothing")
	}
	return strconv.ParseInt(f[len(f)-1], 10, 64)
}

func (p *Plan) newDir(i int) string { return path.Join(p.work, strconv.Itoa(i)) }
func (p *Plan) oldDir(i int) string { return path.Join(p.Backup, strconv.Itoa(i)) }

// Apply uploads and unpacks everything, then swaps it in with the server and apps stopped. On any
// error the VM keeps, or gets back, what it had.
func (p *Plan) Apply(ctx context.Context) (err error) {
	g := p.g
	var created []string
	swapped := false
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), g.UndoTimeout)
		defer cancel()
		_, _ = g.Run(cctx, "rm", "-rf", "--", p.work, p.incoming)
		if err != nil && !swapped {
			_, _ = g.Run(cctx, "rmdir", "--", p.Backup) // only goes when empty
			for _, v := range created {
				_, _ = g.Run(cctx, "docker", "volume", "rm", v)
			}
		}
	}()
	if _, err := g.User(ctx, "mkdir", "-m", "0700", p.incoming); err != nil {
		return fmt.Errorf("make the upload folder: %w", err)
	}
	if _, err := g.Run(ctx, "install", "-d", "-m", "0700", p.work, p.Backup); err != nil {
		return err
	}
	for i := range p.targets {
		t := &p.targets[i]
		up := path.Join(p.incoming, strconv.Itoa(i)+".tar")
		if err := g.Copy(ctx, t.tar, up); err != nil {
			return fmt.Errorf("upload %s: %w", t.Label, err)
		}
		if _, err := g.Run(ctx, "install", "-d", "-m", "0700", p.newDir(i)); err != nil {
			return err
		}
		if _, err := g.Run(ctx, "tar", "--numeric-owner", "--xattrs", "-C", p.newDir(i), "-xpf", up); err != nil {
			return fmt.Errorf("unpack %s: %w", t.Label, err)
		}
		if _, err := g.Run(ctx, "rm", "-f", "--", up); err != nil {
			return err
		}
		if t.Create != "" {
			if _, err := g.Run(ctx, "docker", "volume", "create", t.Create); err != nil {
				return fmt.Errorf("create volume %s: %w", t.Create, err)
			}
			created = append(created, t.Create)
			out, err := g.Run(ctx, "docker", "volume", "inspect", "--format", "{{.Mountpoint}}", t.Create)
			if err != nil {
				return err
			}
			if t.Live = strings.TrimSpace(string(out)); !path.IsAbs(t.Live) {
				return fmt.Errorf("volume %s has no folder", t.Create)
			}
		}
	}
	if err := p.sameDisk(ctx); err != nil {
		return err
	}
	swapped, err = p.swapWhileStopped(ctx)
	return err
}

// sameDisk makes every move a rename. A copy across disks can stop halfway, and putting back a
// half copy would delete the good one.
func (p *Plan) sameDisk(ctx context.Context) error {
	want, err := p.g.Run(ctx, "stat", "-c", "%d", "--", p.Backup)
	if err != nil {
		return err
	}
	for _, t := range p.targets {
		for _, dir := range []string{p.work, t.Live} {
			got, err := p.g.Run(ctx, "stat", "-c", "%d", "--", dir)
			if err != nil {
				return err
			}
			if strings.TrimSpace(string(got)) != strings.TrimSpace(string(want)) {
				return fmt.Errorf("%s is on another disk in the VM, so it cannot be replaced safely; nothing was changed", t.Label)
			}
		}
	}
	return nil
}

func (g Guest) holdPaths() (dropIn, marker string) {
	return path.Join("/etc/systemd/system", g.Unit+".d", "10-import-hold.conf"), path.Join(g.Root, holdName)
}

// hold keeps the server from starting on any path, also after a reboot, and flushes the disk.
func (g Guest) hold(ctx context.Context) error {
	dropIn, marker := g.holdPaths()
	const script = `set -e; mkdir -p "$(dirname "$1")"; printf '[Unit]\nConditionPathExists=!%s\n' "$2" > "$1"; touch "$2"; systemctl daemon-reload; sync`
	_, err := g.Run(ctx, "sh", "-c", script, "sh", dropIn, marker)
	return err
}

func (g Guest) release(ctx context.Context) error {
	_, marker := g.holdPaths()
	_, err := g.Run(ctx, "sh", "-c", `rm -f -- "$1" && sync`, "sh", marker)
	return err
}

// CleanStale removes uploads and unpacked copies an interrupted import left.
func (g Guest) CleanStale(ctx context.Context) error {
	_, err := g.Run(ctx, "sh", "-c", `rm -rf -- "$1"/"$3"* "$2"/"$3"*`, "sh", g.Root, incomingRoot, workPrefix)
	return err
}

func (g Guest) running(ctx context.Context) ([]string, error) {
	out, err := g.Run(ctx, "docker", "ps", "--format", "{{.Names}}")
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	return strings.Fields(string(out)), nil
}

func (g Guest) stopContainers(ctx context.Context, names []string) error {
	for _, n := range names {
		if _, err := g.Run(ctx, "docker", "stop", n); err != nil {
			return fmt.Errorf("stop %s: %w", n, err)
		}
	}
	return nil
}

// start runs the containers in the reverse order of stopping, then the server. unfinished means
// the record must stay, so `vm recover` can do this again.
func (g Guest) start(ctx context.Context, stopped []string) (unfinished bool, _ error) {
	var errs []error
	if err := g.release(ctx); err != nil {
		return true, fmt.Errorf("allow the server to start: %w", err)
	}
	for i := len(stopped) - 1; i >= 0; i-- {
		if _, err := g.Run(ctx, "docker", "start", stopped[i]); err != nil {
			errs = append(errs, fmt.Errorf("start %s: %w", stopped[i], err))
		}
	}
	if _, err := g.Run(ctx, "systemctl", "start", g.Unit); err != nil {
		errs = append(errs, fmt.Errorf("start the server: %w", err))
		unfinished = true
	}
	return unfinished || ctx.Err() != nil, errors.Join(errs...)
}

// putBack moves only what was really set aside, so it is safe to run twice.
func (g Guest) putBack(ctx context.Context, st State) error {
	var errs []error
	for i := len(st.Targets) - 1; i >= 0; i-- {
		old := path.Join(st.Backup, strconv.Itoa(i))
		if _, err := g.Run(ctx, "sh", "-c", `if test -e "$2"; then rm -rf -- "$1" && mv -T -- "$2" "$1"; fi`, "sh", st.Targets[i].Live, old); err != nil {
			errs = append(errs, fmt.Errorf("put %s back: %w", st.Targets[i].Label, err))
		}
	}
	if len(errs) == 0 {
		if _, err := g.Run(ctx, "sync"); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (g Guest) removeVolumes(ctx context.Context, st State) {
	for _, t := range st.Targets {
		if t.Create != "" {
			_, _ = g.Run(ctx, "docker", "volume", "rm", t.Create)
		}
	}
}

func (g Guest) check(st State) error {
	if !strings.HasPrefix(st.Backup, path.Join(g.Root, backupPrefix)) || path.Clean(st.Backup) != st.Backup {
		return fmt.Errorf("%q is not an import backup folder, nothing was changed", st.Backup)
	}
	for _, t := range st.Targets {
		if !path.IsAbs(t.Live) || path.Clean(t.Live) != t.Live || strings.Count(t.Live, "/") < 3 {
			return fmt.Errorf("%q is not a folder an import replaces, nothing was changed", t.Live)
		}
	}
	return nil
}

// Undo puts back what an unfinished import set aside, also one cut off by a power loss.
func (g Guest) Undo(ctx context.Context, st State) error {
	if err := g.check(st); err != nil {
		return err
	}
	// An interrupt must not leave the server held or half started.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), g.UndoTimeout)
	defer cancel()
	if err := g.hold(ctx); err != nil {
		return err
	}
	if _, err := g.Run(ctx, "systemctl", "stop", g.Unit); err != nil {
		return fmt.Errorf("stop the server: %w", err)
	}
	up, err := g.running(ctx)
	if err != nil {
		return err
	}
	if err := g.stopContainers(ctx, up); err != nil {
		return err
	}
	if err := g.putBack(ctx, st); err != nil {
		return fmt.Errorf("%w; the server stays stopped and the old data is in %s in the VM", err, st.Backup)
	}
	g.removeVolumes(ctx, st)
	again := slices.Clone(st.Stopped)
	// After a finished swap the running containers may belong to the archive.
	if st.Step != StepSwapped {
		for _, n := range up {
			if !slices.Contains(again, n) {
				again = append(again, n)
			}
		}
	}
	unfinished, serr := g.start(ctx, again)
	ierr := g.Isolated(ctx)
	if !unfinished {
		serr = errors.Join(serr, g.Record(nil))
	}
	if ierr != nil {
		g.FailClosed(ctx)
		return errors.Join(fmt.Errorf("the old data is back, but the isolation check did not pass so the VM was stopped: %w", ierr), serr)
	}
	if serr != nil {
		return fmt.Errorf("the old data is back but not everything started: %w", serr)
	}
	return nil
}

// Keep accepts a swap that finished but was never verified.
func (g Guest) Keep(ctx context.Context, st State) error {
	if st.Step != StepSwapped {
		return errors.New("the import did not finish, so what is there cannot be kept; use --restore. Nothing was changed")
	}
	if _, err := g.start(ctx, st.Stopped); err != nil {
		return err
	}
	if err := g.Healthy(ctx); err != nil {
		return fmt.Errorf("the server does not answer, use --restore: %w", err)
	}
	if err := g.Isolated(ctx); err != nil {
		g.FailClosed(ctx)
		return fmt.Errorf("the isolation check did not pass, so the VM was stopped; use --restore: %w", err)
	}
	return g.Record(nil)
}

// swapWhileStopped reports swapped only when the new data is left in place.
func (p *Plan) swapWhileStopped(ctx context.Context) (swapped bool, err error) {
	g := p.g
	st := State{Step: StepHolding, Backup: p.Backup}
	for _, t := range p.targets {
		st.Targets = append(st.Targets, StateTarget{Label: t.Label, Live: t.Live, Create: t.Create})
	}
	// Written before anything stops.
	if err := g.Record(&st); err != nil {
		return false, fmt.Errorf("record the import, nothing was changed: %w", err)
	}
	// Once something stopped, an interrupt no longer cuts the work off.
	bounded := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.WithoutCancel(ctx), g.UndoTimeout)
	}
	cctx, cancel := bounded()
	defer cancel()
	var stopped []string
	var before []string // every container name before the new data ran
	fail := func(cause error, isolation bool) (bool, error) {
		// Its own limit: a hung step may have used up the one above.
		uctx, ucancel := bounded()
		defer ucancel()
		if uerr := g.putBack(uctx, st); uerr != nil {
			// Nothing is started on half restored data.
			herr := g.hold(uctx)
			return true, fmt.Errorf("%w; the old data could not all be put back and the server stays stopped. It is in %s in the VM; run `vm recover --restore --yes`: %w", cause, p.Backup, errors.Join(uerr, herr))
		}
		unfinished, serr := g.start(uctx, stopped)
		var rerr error
		if unfinished {
			rerr = errors.New("the old data is back but the server was not started; run `vm recover --restore --yes`")
		} else {
			rerr = g.Record(nil)
		}
		if isolation {
			g.FailClosed(uctx)
		}
		return false, errors.Join(cause, serr, rerr)
	}
	if err := g.hold(cctx); err != nil {
		return fail(fmt.Errorf("hold the server: %w", err), false)
	}
	if _, err := g.Run(cctx, "systemctl", "stop", g.Unit); err != nil {
		return fail(fmt.Errorf("stop the server: %w", err), false)
	}
	// Listed only now: a running server can start a container at any time.
	inv, err := databackup.List(cctx, g.Run)
	if err != nil {
		return fail(err, false)
	}
	for _, databases := range []bool{false, true} {
		for _, c := range inv.Containers {
			if c.Running && c.Database == databases {
				stopped = append(stopped, c.Name)
			}
		}
	}
	for _, c := range inv.Containers {
		before = append(before, c.Name)
	}
	st.Stopped = stopped
	if err := g.Record(&st); err != nil {
		return fail(err, false)
	}
	if err := g.stopContainers(cctx, stopped); err != nil {
		return fail(err, false)
	}
	if ctx.Err() != nil {
		return fail(ctx.Err(), false)
	}
	st.Step = StepSwapping
	if err := g.Record(&st); err != nil {
		return fail(err, false)
	}
	for i, t := range p.targets {
		if _, err := g.Run(cctx, "mv", "-T", "--", t.Live, p.oldDir(i)); err != nil {
			return fail(fmt.Errorf("set %s aside: %w", t.Label, err), false)
		}
		if _, err := g.Run(cctx, "mv", "-T", "--", path.Join(p.newDir(i), t.sub), t.Live); err != nil {
			return fail(fmt.Errorf("put in %s: %w", t.Label, err), false)
		}
	}
	if _, err := g.Run(cctx, "sync"); err != nil {
		return fail(err, false)
	}
	st.Step = StepSwapped
	if err := g.Record(&st); err != nil {
		return fail(err, false)
	}
	isolation := false
	_, err = g.start(cctx, stopped)
	if err == nil {
		err = g.Healthy(cctx)
	}
	if err == nil {
		if err = g.Isolated(cctx); err != nil {
			isolation = true
			err = fmt.Errorf("the isolation check did not pass, the VM is being stopped: %w", err)
		}
	}
	if err == nil {
		if err := g.Record(nil); err != nil {
			return true, fmt.Errorf("the data was restored but its record was not cleared, run `vm recover --keep`: %w", err)
		}
		return true, nil
	}
	sctx, scancel := bounded()
	defer scancel()
	serr := g.hold(sctx)
	if serr == nil {
		_, serr = g.Run(sctx, "systemctl", "stop", g.Unit)
	}
	// The restored server may have started containers that were not there before.
	up, lerr := g.running(sctx)
	if serr == nil {
		serr = errors.Join(lerr, g.stopContainers(sctx, up))
	}
	if serr != nil {
		if isolation {
			g.FailClosed(sctx)
		}
		return true, fmt.Errorf("the restored server is not healthy (%w) and could not be stopped: %w. The old data is in %s in the VM; run `vm recover --restore --yes`", err, serr, p.Backup)
	}
	for _, n := range up {
		if !slices.Contains(before, n) {
			_, _ = g.Run(sctx, "docker", "rm", n)
		}
	}
	return fail(fmt.Errorf("the restored server was not accepted, the old data was put back: %w", err), isolation)
}
