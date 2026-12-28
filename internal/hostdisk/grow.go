// Package hostdisk grows the root partition and filesystem into unused space. It never shrinks.
package hostdisk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/diskfree"
)

// Fixed binaries; nothing else is ever executed.
const (
	BinFindmnt   = "/usr/bin/findmnt"
	BinGrowpart  = "/usr/bin/growpart"
	BinResize2fs = "/usr/sbin/resize2fs"
	BinXFSGrowfs = "/usr/sbin/xfs_growfs"
)

const sectorBytes = 512

// Host is the part of the machine Plan and Grow touch; tests swap in a fake.
type Host interface {
	Run(ctx context.Context, name string, args ...string) (output []byte, exitCode int, err error)
	ReadFile(name string) ([]byte, error)
	ReadDir(name string) ([]string, error)
	FilesystemBytes(mount string) (int64, error)
}

// Plan is what growing the root filesystem would do.
type Plan struct {
	Device          string   `json:"device,omitempty"`
	Disk            string   `json:"disk,omitempty"`
	Partition       int      `json:"partition,omitempty"`
	Filesystem      string   `json:"filesystem,omitempty"`
	DiskBytes       int64    `json:"disk_bytes"`
	FilesystemBytes int64    `json:"filesystem_bytes"`
	UnusedBytes     int64    `json:"unused_bytes"`
	GrowPartition   bool     `json:"grow_partition"`
	CanGrow         bool     `json:"can_grow"`
	Reason          string   `json:"reason,omitempty"`
	ManualSteps     []string `json:"manual_steps,omitempty"`
}

func refuse(p Plan, reason string, steps ...string) Plan {
	// ref: 526f230f3f68
	p.CanGrow, p.Reason, p.ManualSteps = false, reason, steps
	return p
}

// Inspect reads the root filesystem's layout and changes nothing. minUnused is the smallest gain worth offering.
func Inspect(ctx context.Context, h Host, minUnused int64) (Plan, error) {
	out, code, err := h.Run(ctx, BinFindmnt, "-n", "-o", "SOURCE,FSTYPE", "/")
	if err != nil || code != 0 {
		return Plan{}, fmt.Errorf("find the root filesystem: exit %d: %w", code, errors.Join(err))
	}
	f := strings.Fields(string(out))
	if len(f) != 2 {
		return Plan{}, errors.New("find the root filesystem: unexpected findmnt output")
	}
	p := Plan{Device: f[0], Filesystem: f[1]}
	name := path.Base(p.Device)
	if !strings.HasPrefix(p.Device, "/dev/") || strings.HasPrefix(p.Device, "/dev/mapper/") || strings.HasPrefix(name, "dm-") || strings.HasPrefix(name, "md") {
		return refuse(p, "the root filesystem is on LVM, RAID or another layered device, which is not grown automatically",
			"growpart <disk> <partition>", "pvresize <partition>", "lvextend -r -l +100%FREE <volume>"), nil
	}
	if p.Filesystem != "ext4" && p.Filesystem != "xfs" {
		return refuse(p, "only ext4 and xfs are grown automatically", "Grow the "+p.Filesystem+" filesystem with its own tool."), nil
	}
	num, err := readInt(h, "/sys/class/block/"+name+"/partition")
	if err != nil {
		return refuse(p, "the root device is not a partition this tool understands"), nil
	}
	p.Partition = int(num)
	disk := parentDisk(name)
	p.Disk = "/dev/" + disk
	start, err1 := readInt(h, "/sys/class/block/"+name+"/start")
	size, err2 := readInt(h, "/sys/class/block/"+name+"/size")
	total, err3 := readInt(h, "/sys/class/block/"+disk+"/size")
	if err := errors.Join(err1, err2, err3); err != nil {
		return Plan{}, fmt.Errorf("read the partition layout: %w", err)
	}
	p.DiskBytes = total * sectorBytes
	p.FilesystemBytes, err = h.FilesystemBytes("/")
	if err != nil {
		return Plan{}, fmt.Errorf("read the filesystem size: %w", err)
	}
	siblings, err := h.ReadDir("/sys/class/block/" + disk)
	if err != nil {
		return Plan{}, fmt.Errorf("list partitions: %w", err)
	}
	last := true
	for _, s := range siblings {
		if s == name || !strings.HasPrefix(s, disk) {
			continue
		}
		if other, err := readInt(h, "/sys/class/block/"+s+"/start"); err == nil && other > start {
			last = false
		}
	}
	tail := (total - start - size) * sectorBytes
	p.GrowPartition = last && tail >= minUnused
	// A filesystem well short of its partition means an earlier grow stopped halfway.
	short := size*sectorBytes - p.FilesystemBytes
	overhead := size * sectorBytes / 20
	switch {
	case p.GrowPartition:
		p.UnusedBytes = tail + max(short-overhead, 0)
	case short-overhead >= minUnused:
		p.UnusedBytes = short - overhead
	case !last && tail >= minUnused:
		return refuse(p, "there is free space, but another partition sits after the root partition"), nil
	default:
		return refuse(p, "there is no unused space to grow into; resize the disk at your provider first"), nil
	}
	p.CanGrow = true
	return p, nil
}

// Grow applies a plan from Inspect.
func Grow(ctx context.Context, h Host, p Plan) error {
	if !p.CanGrow {
		return errors.New("this disk cannot be grown")
	}
	if p.GrowPartition {
		out, code, err := h.Run(ctx, BinGrowpart, p.Disk, strconv.Itoa(p.Partition))
		if err != nil {
			return fmt.Errorf("grow the partition (is cloud-guest-utils installed?): %w", err)
		}
		if code != 0 && !strings.Contains(string(out), "NOCHANGE") {
			return fmt.Errorf("grow the partition: exit %d: %s", code, strings.TrimSpace(string(out)))
		}
	}
	bin, arg := BinResize2fs, p.Device
	if p.Filesystem == "xfs" {
		bin, arg = BinXFSGrowfs, "/"
	}
	out, code, err := h.Run(ctx, bin, arg)
	if err != nil || code != 0 {
		return fmt.Errorf("grow the filesystem: exit %d: %s: %w", code, strings.TrimSpace(string(out)), errors.Join(err))
	}
	return nil
}

// parentDisk strips the partition suffix: sda1 -> sda, nvme0n1p2 -> nvme0n1.
func parentDisk(part string) string {
	trimmed := strings.TrimRight(part, "0123456789")
	if before, ok := strings.CutSuffix(trimmed, "p"); ok && before != "" && before[len(before)-1] >= '0' && before[len(before)-1] <= '9' {
		return before
	}
	return trimmed
}

func readInt(h Host, name string) (int64, error) {
	raw, err := h.ReadFile(name)
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", name, err)
	}
	return strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
}

// System is the Host over the real machine.
type System struct{}

// Run implements Host.
func (System) Run(ctx context.Context, name string, args ...string) ([]byte, int, error) {
	switch name {
	case BinFindmnt, BinGrowpart, BinResize2fs, BinXFSGrowfs:
	default:
		return nil, -1, fmt.Errorf("run %s: not an allowed disk tool", name)
	}
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed binary, args from sysfs-derived device names
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return out, exitErr.ExitCode(), nil
	}
	if err != nil {
		return out, -1, fmt.Errorf("run %s: %w", name, err)
	}
	return out, 0, nil
}

// ReadFile implements Host.
func (System) ReadFile(name string) ([]byte, error) {
	return os.ReadFile(name) //nolint:gosec // fixed /sys paths
}

// FilesystemBytes implements Host.
func (System) FilesystemBytes(mount string) (int64, error) {
	info, err := diskfree.Stat(mount)
	if err != nil {
		return 0, fmt.Errorf("statfs %s: %w", mount, err)
	}
	return info.Total, nil
}

// ReadDir implements Host.
func (System) ReadDir(name string) ([]string, error) {
	entries, err := os.ReadDir(name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out, nil
}
