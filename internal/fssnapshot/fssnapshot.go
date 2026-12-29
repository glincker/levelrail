// Package fssnapshot takes instant snapshots of a volume that is its own ZFS
// dataset or Btrfs subvolume, and refuses anything it could not roll back alone.
package fssnapshot

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Volume backends.
const (
	KindZFS   = "zfs"
	KindBtrfs = "btrfs"
)

const (
	namePrefix = "lr-"
	nameLayout = "20060102-150405"
	btrfsDir   = ".lr-snapshots"
)

var (
	// ErrUnsupported is a volume that is not its own dataset or subvolume.
	ErrUnsupported = errors.New("fssnapshot: this volume is not its own ZFS dataset or Btrfs subvolume")
	// ErrNoSnapshot is an unknown snapshot name.
	ErrNoSnapshot = errors.New("fssnapshot: no such snapshot")
	// ErrNewerForeign is a ZFS rollback that would destroy snapshots made by someone else.
	ErrNewerForeign = errors.New("fssnapshot: newer snapshots made outside Levelrail would be destroyed, remove them first")
)

// ErrChanged is a rollback that would destroy other snapshots than the ones that were agreed to.
var ErrChanged = errors.New("fssnapshot: the snapshots this rollback destroys changed, look at them again")

var snapshotName = regexp.MustCompile(`^lr-[0-9]{8}-[0-9]{6}$`)

// Target is a volume that can be snapshotted.
type Target struct {
	Kind string `json:"kind"`
	// Path is the volume directory, Dataset the ZFS dataset behind it.
	Path    string `json:"path"`
	Dataset string `json:"dataset,omitempty"`
}

// Snapshot is one point in time of a volume.
type Snapshot struct {
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

// Tool runs zfs and btrfs.
type Tool struct {
	run func(ctx context.Context, argv ...string) ([]byte, error)
	now func() time.Time
}

// New is the live tool.
func New() *Tool {
	// ref: ec6d7a578747
	return &Tool{now: time.Now, run: func(ctx context.Context, argv ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) // #nosec G204 -- zfs or btrfs with fixed verbs, operands come from Detect and validated names
		cmd.WaitDelay = time.Second
		return cmd.Output()
	}}
}

// Detect reports how the directory can be snapshotted.
func (t *Tool) Detect(ctx context.Context, path string) (Target, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return Target{}, ErrUnsupported
	}
	var causes []error
	note := func(step string, err error) {
		// A tool that is not installed is the ordinary case, not a failure.
		if err == nil || errors.Is(err, exec.ErrNotFound) {
			return
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		causes = append(causes, fmt.Errorf("%s: %w", step, err))
	}
	raw, err := t.run(ctx, "zfs", "list", "-H", "-t", "filesystem", "-o", "name,mountpoint")
	note("zfs list", err)
	if err == nil {
		if ds, ok := ownDataset(string(raw), path); ok {
			return Target{Kind: KindZFS, Path: path, Dataset: ds}, nil
		}
	}
	_, err = t.run(ctx, "btrfs", "subvolume", "show", path)
	note("btrfs subvolume show", err)
	if err == nil {
		// A nested subvolume would be left out of the snapshot and lost on rollback.
		nested, err := t.run(ctx, "btrfs", "subvolume", "list", "-o", path)
		note("btrfs subvolume list", err)
		if err == nil && strings.TrimSpace(string(nested)) == "" {
			return Target{Kind: KindBtrfs, Path: path}, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return Target{}, fmt.Errorf("fssnapshot: detect: %w", err)
	}
	if len(causes) > 0 {
		return Target{}, fmt.Errorf("%w (%w)", ErrUnsupported, errors.Join(causes...))
	}
	return Target{}, ErrUnsupported
}

// ownDataset finds the dataset mounted exactly at path with no child datasets.
func ownDataset(list, path string) (string, bool) {
	var found string
	var names []string
	for _, line := range strings.Split(list, "\n") {
		name, mount, ok := strings.Cut(line, "\t")
		if !ok || strings.HasPrefix(name, "-") {
			continue
		}
		names = append(names, name)
		if mount == path {
			found = name
		}
	}
	if found == "" || slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, found+"/") }) {
		return "", false
	}
	return found, true
}

func btrfsSnapshots(target Target) string { return filepath.Join(filepath.Dir(target.Path), btrfsDir) }

// List returns Levelrail's snapshots, newest first.
func (t *Tool) List(ctx context.Context, target Target) ([]Snapshot, error) {
	var names []string
	if target.Kind == KindZFS {
		all, err := t.zfsNames(ctx, target.Dataset)
		if err != nil {
			return nil, err
		}
		names = all
	} else {
		entries, err := os.ReadDir(btrfsSnapshots(target))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("fssnapshot: list: %w", err)
		}
		for _, e := range entries {
			names = append(names, e.Name())
		}
	}
	out := []Snapshot{}
	for _, n := range names {
		if !snapshotName.MatchString(n) {
			continue
		}
		at, err := time.ParseInLocation(nameLayout, strings.TrimPrefix(n, namePrefix), time.UTC)
		if err == nil {
			out = append(out, Snapshot{Name: n, At: at})
		}
	}
	slices.SortFunc(out, func(a, b Snapshot) int { return b.At.Compare(a.At) })
	return out, nil
}

// zfsNames lists every snapshot of the dataset, oldest first.
func (t *Tool) zfsNames(ctx context.Context, dataset string) ([]string, error) {
	raw, err := t.run(ctx, "zfs", "list", "-H", "-t", "snapshot", "-d", "1", "-s", "createtxg", "-o", "name", dataset)
	if err != nil {
		return nil, fmt.Errorf("fssnapshot: list snapshots: %w", err)
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		if _, name, ok := strings.Cut(strings.TrimSpace(line), "@"); ok {
			out = append(out, name)
		}
	}
	return out, nil
}

// Create takes a snapshot now.
func (t *Tool) Create(ctx context.Context, target Target) (Snapshot, error) {
	at := t.now().UTC().Truncate(time.Second)
	name := namePrefix + at.Format(nameLayout)
	var err error
	if target.Kind == KindZFS {
		_, err = t.run(ctx, "zfs", "snapshot", target.Dataset+"@"+name)
	} else if err = os.MkdirAll(btrfsSnapshots(target), 0o700); err == nil {
		_, err = t.run(ctx, "btrfs", "subvolume", "snapshot", "-r", target.Path, filepath.Join(btrfsSnapshots(target), name))
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("fssnapshot: create: %w", err)
	}
	return Snapshot{Name: name, At: at}, nil
}

// Lost names the snapshots a rollback to name would destroy. Btrfs destroys none.
func (t *Tool) Lost(ctx context.Context, target Target, name string) ([]string, error) {
	have, err := t.List(ctx, target)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(have, func(s Snapshot) bool { return s.Name == name }) {
		return nil, ErrNoSnapshot
	}
	if target.Kind != KindZFS {
		return []string{}, nil
	}
	all, err := t.zfsNames(ctx, target.Dataset)
	if err != nil {
		return nil, err
	}
	newer := all[slices.Index(all, name)+1:]
	for _, n := range newer {
		if !snapshotName.MatchString(n) {
			return nil, ErrNewerForeign
		}
	}
	return append([]string{}, newer...), nil
}

// Rollback puts the volume back. agreed names the newer snapshots the user accepted losing, and unused runs
// last and must refuse while anything uses the volume. On Btrfs the current data is kept beside the volume.
func (t *Tool) Rollback(ctx context.Context, target Target, name string, agreed []string, unused func(context.Context) error) (kept string, err error) {
	lost, err := t.Lost(ctx, target, name)
	if err != nil {
		return "", err
	}
	agreed = slices.Clone(agreed)
	slices.Sort(agreed)
	if !slices.Equal(slices.Sorted(slices.Values(lost)), agreed) {
		return "", ErrChanged
	}
	if err := unused(ctx); err != nil {
		return "", err
	}
	if target.Kind == KindZFS {
		argv := []string{"zfs", "rollback", target.Dataset + "@" + name}
		if len(lost) > 0 {
			argv = []string{"zfs", "rollback", "-r", target.Dataset + "@" + name}
		}
		if _, err := t.run(ctx, argv...); err != nil {
			return "", fmt.Errorf("fssnapshot: rollback: %w", err)
		}
		return "", nil
	}
	kept = target.Path + ".before-rollback-" + strconv.FormatInt(t.now().Unix(), 10)
	if err := os.Rename(target.Path, kept); err != nil {
		return "", fmt.Errorf("fssnapshot: set current data aside: %w", err)
	}
	if _, err := t.run(ctx, "btrfs", "subvolume", "snapshot", filepath.Join(btrfsSnapshots(target), name), target.Path); err != nil {
		return "", errors.Join(fmt.Errorf("fssnapshot: rollback: %w", err), os.Rename(kept, target.Path))
	}
	return kept, nil
}
