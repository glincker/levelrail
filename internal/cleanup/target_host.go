package cleanup

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/hostpatch"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Host cache targets that Docker cleanup does not reach.
const (
	TargetHostJournal = "host.journal"
	TargetHostApt     = "host.apt_cache"
	TargetHostKernels = "host.old_kernels"
)

const (
	journalDir     = "/var/log/journal"
	aptArchiveDir  = "/var/cache/apt/archives"
	dpkgStatusPath = "/var/lib/dpkg/status"
	osReleasePath  = "/proc/sys/kernel/osrelease"
)

var errNoApt = errors.New("only apt based servers (Debian, Ubuntu) are supported")

type hostTarget struct {
	meta Meta
	run  func(ctx context.Context, days int, dry bool) (Impact, error)
}

func (t *hostTarget) Meta() Meta { return t.meta }

func (t *hostTarget) Measure(ctx context.Context) (Usage, error) {
	// ref: a44cc277c0eb
	imp, err := t.run(ctx, 0, true)
	if err != nil {
		return Usage{}, err
	}
	return Usage{Rows: imp.Rows, Bytes: imp.Bytes}, nil
}

func (t *hostTarget) Preview(ctx context.Context, days int) (Impact, error) {
	return t.run(ctx, days, true)
}

func (t *hostTarget) Run(ctx context.Context, days int, opts RunOptions) Result {
	imp, err := t.run(ctx, days, opts.DryRun)
	res := Result{Rows: imp.Rows, Bytes: imp.Bytes}
	if err != nil {
		res.Err = fmt.Errorf("cleanup: %s: %w", t.meta.ID, err)
	}
	return res
}

// HostCaches is the machine the targets work on; Root prefixes every read in tests.
type HostCaches struct {
	Runner hostpatch.Runner
	Root   string
	Now    func() time.Time
}

// RegisterHostCaches adds the journal, apt cache and old kernel targets.
func RegisterHostCaches(r *Registry, h HostCaches) {
	if h.Now == nil {
		h.Now = time.Now
	}
	add := func(id, title, desc string, run func(context.Context, int, bool) (Impact, error)) {
		m := baseMeta(id, CategoryOther, title, desc, runtimesettings.KeyCleanupHostCacheDays)
		m.Origin, m.Destructive, m.RunsAtZero = OriginNew, true, true
		r.Register(&hostTarget{meta: m, run: run})
	}
	add(TargetHostJournal, "System journal", "Old systemd journal files on this server.", h.journal)
	add(TargetHostApt, "Package download cache", "Downloaded .deb files apt keeps after installing.", h.aptCache)
	add(TargetHostKernels, "Old kernels", "Kernel packages apt no longer needs. The running kernel and one previous are kept.", h.oldKernels)
}

// filesMatching sizes files under dir with suffix that were last written before cutoff.
func (h HostCaches) filesMatching(dir, suffix string, cutoff time.Time) (Impact, error) {
	var imp Impact
	err := filepath.WalkDir(h.Root+dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
				return nil
			}
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), suffix) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil //nolint:nilerr // a file rotated away mid walk is simply not counted
		}
		if info.ModTime().Before(cutoff) {
			imp.Rows++
			imp.Bytes += info.Size()
		}
		return nil
	})
	if err != nil {
		return imp, fmt.Errorf("walk %s: %w", dir, err)
	}
	return imp, nil
}

func (h HostCaches) exec(ctx context.Context, name string, args ...string) (string, error) {
	out, code, err := h.Runner.Run(ctx, []string{"LC_ALL=C", "DEBIAN_FRONTEND=noninteractive"}, name, args...)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("%s exited %d: %s", name, code, hostpatch.LastLines(string(out), 5))
	}
	return string(out), nil
}

func (h HostCaches) journal(ctx context.Context, days int, dry bool) (Impact, error) {
	if days <= 0 && !dry {
		return Impact{}, nil
	}
	imp, err := h.filesMatching(journalDir, ".journal", h.Now().AddDate(0, 0, -days))
	if err != nil || dry {
		return imp, err
	}
	_, err = h.exec(ctx, hostpatch.BinJournalctl, "--rotate", "--vacuum-time="+strconv.Itoa(days)+"d")
	return imp, err
}

func (h HostCaches) aptCache(ctx context.Context, _ int, dry bool) (Impact, error) {
	if !h.Runner.FileExists(hostpatch.BinAptGet) {
		return Impact{}, errNoApt
	}
	imp, err := h.filesMatching(aptArchiveDir, ".deb", h.Now().Add(time.Hour))
	if err != nil || dry {
		return imp, err
	}
	_, err = h.exec(ctx, hostpatch.BinAptGet, "clean")
	return imp, err
}

func (h HostCaches) oldKernels(ctx context.Context, _ int, dry bool) (Impact, error) {
	if !h.Runner.FileExists(hostpatch.BinAptGet) {
		return Impact{}, errNoApt
	}
	running, err := os.ReadFile(h.Root + osReleasePath)
	if err != nil {
		return Impact{}, fmt.Errorf("read the running kernel: %w", err)
	}
	sim, err := h.exec(ctx, hostpatch.BinAptGet, "-s", "autoremove", "--purge")
	if err != nil {
		return Impact{}, err
	}
	names := removableKernels(simulatedRemovals(sim), strings.TrimSpace(string(running)))
	imp := Impact{Rows: int64(len(names)), Bytes: h.installedBytes(names)}
	if dry || len(names) == 0 {
		return imp, nil
	}
	check, err := h.exec(ctx, hostpatch.BinAptGet, append([]string{"-s", "purge"}, names...)...)
	if err != nil {
		return Impact{}, err
	}
	for _, n := range simulatedRemovals(check) {
		if !slices.Contains(names, n) {
			return Impact{}, fmt.Errorf("purging the old kernels would also remove %s, nothing was removed", n)
		}
	}
	_, err = h.exec(ctx, hostpatch.BinAptGet, append([]string{"-y", "purge"}, names...)...)
	return imp, err
}

// simulatedRemovals reads the "Remv name" and "Purg name" lines of apt-get -s.
func simulatedRemovals(out string) []string {
	var names []string
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Fields(line)
		if len(f) > 1 && (f[0] == "Remv" || f[0] == "Purg") {
			names = append(names, f[1])
		}
	}
	return names
}

var kernelPrefixes = []string{"linux-image-", "linux-modules-extra-", "linux-modules-", "linux-headers-"}

func kernelVersion(pkg string) (string, bool) {
	for _, p := range kernelPrefixes {
		if v, ok := strings.CutPrefix(pkg, p); ok && v != "" && v[0] >= '0' && v[0] <= '9' {
			return v, true
		}
	}
	return "", false
}

// removableKernels keeps the running kernel and the newest other one among apt's candidates.
func removableKernels(candidates []string, running string) []string {
	base := strings.TrimSuffix(running, "-generic")
	newest := ""
	for _, c := range candidates {
		if v, ok := kernelVersion(c); ok && strings.HasPrefix(c, "linux-image-") && !strings.Contains(c, base) && compareVersions(v, newest) > 0 {
			newest = v
		}
	}
	keep := strings.TrimSuffix(newest, "-generic")
	var out []string
	for _, c := range candidates {
		if _, ok := kernelVersion(c); !ok || strings.Contains(c, base) || (keep != "" && strings.Contains(c, keep)) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// compareVersions orders kernel versions by their numeric parts.
func compareVersions(a, b string) int {
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
	}
	return slices.CompareFunc(split(a), split(b), func(x, y string) int {
		nx, _ := strconv.Atoi(x)
		ny, _ := strconv.Atoi(y)
		return nx - ny
	})
}

func (h HostCaches) installedBytes(names []string) int64 {
	f, err := os.Open(h.Root + dpkgStatusPath)
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	var total int64
	wanted := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "Package: "); ok {
			wanted = slices.Contains(names, v)
		} else if v, ok := strings.CutPrefix(sc.Text(), "Installed-Size: "); ok && wanted {
			n, _ := strconv.ParseInt(v, 10, 64)
			total += n << 10
		}
	}
	return total
}
