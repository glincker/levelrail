// Package hostdisk finds empty disks and turns one into a mounted filesystem.
// It only ever formats a disk it can prove is blank, and refuses otherwise.
package hostdisk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

var (
	// ErrNotEmpty is a disk that holds anything, or cannot be proven blank.
	ErrNotEmpty = errors.New("hostdisk: the disk is not provably empty")
	// ErrChanged is a disk that no longer matches the previewed one.
	ErrChanged = errors.New("hostdisk: the disk changed since the preview, preview again")
	// ErrUnsupported is a host where disks cannot be formatted from here.
	ErrUnsupported = errors.New("hostdisk: adding a disk is not possible on this server")
	// ErrUnknownDisk is a name that lsblk does not list as a disk.
	ErrUnknownDisk = errors.New("hostdisk: no such disk")
)

// How much of a disk is read to prove it is blank: both ends, where tables and superblocks live, and
// points spread over the rest, where raw or encrypted data without a signature shows up.
const (
	sampleEnds   = 1 << 20
	sampleBlock  = 64 << 10
	samplePoints = 256
)

var diskName = regexp.MustCompile(`^(sd[a-z]{1,3}|vd[a-z]{1,3}|xvd[a-z]{1,3}|nvme[0-9]{1,4}n[0-9]{1,4})$`)

// Disk is one block device and, when it cannot be used, why.
type Disk struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	Model     string `json:"model,omitempty"`
	Serial    string `json:"serial,omitempty"`
	Empty     bool   `json:"empty"`
	Reason    string `json:"reason,omitempty"`
}

// Fingerprint ties an apply to the disk that was previewed.
func (d Disk) Fingerprint() string {
	// ref: 0e00cfd39f5f
	sum := sha256.Sum256([]byte(d.Name + "|" + d.Serial + "|" + strconv.FormatInt(d.SizeBytes, 10)))
	return hex.EncodeToString(sum[:8])
}

// FormatPlan is the exact set of steps for one disk.
type FormatPlan struct {
	Disk        Disk     `json:"disk"`
	MountPath   string   `json:"mount_path"`
	Fingerprint string   `json:"fingerprint"`
	Commands    []string `json:"commands"`
}

// Formatter runs the disk tools. The zero value is not usable, use NewFormatter.
type Formatter struct {
	goos      string
	euid      int
	contained bool
	fstab     string
	sysBlock  string
	dev       string
	run       func(ctx context.Context, argv ...string) ([]byte, error)
}

// NewFormatter is the live formatter.
func NewFormatter() *Formatter {
	return &Formatter{
		goos: runtime.GOOS, euid: os.Geteuid(), contained: inContainer(),
		fstab: "/etc/fstab", sysBlock: "/sys/block", dev: "/dev",
		run: func(ctx context.Context, argv ...string) ([]byte, error) {
			return exec.CommandContext(ctx, argv[0], argv[1:]...).Output() // #nosec G204 -- fixed tools, operands validated, no shell
		},
	}
}

func inContainer() bool {
	for _, m := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(m); err == nil {
			return true
		}
	}
	return false
}

// Unsupported says why this host cannot add disks, empty when it can.
func (h *Formatter) Unsupported() string {
	switch {
	case h.goos != "linux":
		return "disks can only be added on Linux"
	case h.contained:
		return "Levelrail runs in a container here, so it cannot mount a disk on the server"
	case h.euid != 0:
		return "adding a disk needs Levelrail to run as root"
	}
	return ""
}

// flex accepts the strings older lsblk versions print for numbers and booleans.
type flex string

func (f *flex) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" {
		s = ""
	}
	*f = flex(s)
	return nil
}

func (f flex) truthy() bool { return f == "1" || f == "true" }

type lsblkDevice struct {
	Name       string        `json:"name"`
	Type       string        `json:"type"`
	Size       flex          `json:"size"`
	FSType     flex          `json:"fstype"`
	PTType     flex          `json:"pttype"`
	Mountpoint flex          `json:"mountpoint"`
	RO         flex          `json:"ro"`
	RM         flex          `json:"rm"`
	Model      flex          `json:"model"`
	Serial     flex          `json:"serial"`
	Children   []lsblkDevice `json:"children"`
}

func parseLsblk(raw []byte) ([]Disk, error) {
	var doc struct {
		Devices []lsblkDevice `json:"blockdevices"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("hostdisk: read lsblk output: %w", err)
	}
	out := []Disk{}
	for _, d := range doc.Devices {
		if d.Type != "disk" || !diskName.MatchString(d.Name) {
			continue
		}
		size, _ := strconv.ParseInt(string(d.Size), 10, 64)
		disk := Disk{Name: d.Name, SizeBytes: size, Model: strings.TrimSpace(string(d.Model)), Serial: string(d.Serial)}
		switch {
		case len(d.Children) > 0:
			disk.Reason = "it has partitions or volumes"
		case d.PTType != "":
			disk.Reason = "it has a partition table"
		case d.FSType != "":
			disk.Reason = "it already holds " + string(d.FSType)
		case d.Mountpoint != "":
			disk.Reason = "it is mounted"
		case d.RO.truthy():
			disk.Reason = "it is read-only"
		case d.RM.truthy():
			disk.Reason = "it is removable"
		case size <= 0:
			disk.Reason = "it reports no size"
		default:
			disk.Empty = true
		}
		out = append(out, disk)
	}
	return out, nil
}

// List returns every disk with whether it is empty.
func (h *Formatter) List(ctx context.Context) ([]Disk, error) {
	if h.goos != "linux" {
		return []Disk{}, nil
	}
	raw, err := h.run(ctx, "lsblk", "--json", "-b", "-o", "NAME,TYPE,SIZE,FSTYPE,PTTYPE,MOUNTPOINT,RO,RM,MODEL,SERIAL")
	if err != nil {
		return nil, fmt.Errorf("hostdisk: list disks: %w", err)
	}
	return parseLsblk(raw)
}

// verifyZero refuses a disk with any non-zero byte in the sample, or one it cannot read.
func (h *Formatter) verifyZero(d Disk) error {
	f, err := os.Open(filepath.Join(h.dev, d.Name)) // #nosec G304 -- name matched diskName
	if err != nil {
		return fmt.Errorf("%w: cannot read %s", ErrNotEmpty, d.Name)
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, sampleEnds)
	check := func(off, n int64) error {
		off = max(0, min(off, d.SizeBytes-n))
		part := buf[:min(n, d.SizeBytes-off)]
		if got, err := f.ReadAt(part, off); got < len(part) {
			return fmt.Errorf("%w: cannot read %s: %w", ErrNotEmpty, d.Name, err)
		}
		if slices.ContainsFunc(part, func(b byte) bool { return b != 0 }) {
			return fmt.Errorf("%w: %s holds data without a known signature, wipe it first if it is not needed", ErrNotEmpty, d.Name)
		}
		return nil
	}
	if err := check(0, sampleEnds); err != nil {
		return err
	}
	if err := check(d.SizeBytes-sampleEnds, sampleEnds); err != nil {
		return err
	}
	for i := range int64(samplePoints) {
		if err := check(d.SizeBytes/samplePoints*i, sampleBlock); err != nil {
			return err
		}
	}
	return nil
}

// verifyBlank asks four independent sources, any doubt refuses.
func (h *Formatter) verifyBlank(ctx context.Context, d Disk) error {
	name := d.Name
	holders, err := os.ReadDir(filepath.Join(h.sysBlock, name, "holders"))
	if err != nil || len(holders) > 0 {
		return fmt.Errorf("%w: something holds %s", ErrNotEmpty, name)
	}
	fstab, err := os.ReadFile(h.fstab) // #nosec G304 -- fixed fstab path
	if err != nil {
		return fmt.Errorf("%w: cannot read %s", ErrNotEmpty, h.fstab)
	}
	if strings.Contains(string(fstab), "/dev/"+name) {
		return fmt.Errorf("%w: %s is listed in %s", ErrNotEmpty, name, h.fstab)
	}
	// blkid exits 2 only when it probed the device and found no signature.
	_, err = h.run(ctx, "blkid", "-p", "/dev/"+name)
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) && exit.ExitCode() == 2 {
		return h.verifyZero(d)
	}
	return fmt.Errorf("%w: blkid found a signature or could not probe %s", ErrNotEmpty, name)
}

// Plan previews formatting one empty disk and mounting it below base.
func (h *Formatter) Plan(ctx context.Context, name, base string) (FormatPlan, error) {
	if reason := h.Unsupported(); reason != "" {
		return FormatPlan{}, fmt.Errorf("%w: %s", ErrUnsupported, reason)
	}
	if !filepath.IsAbs(base) || filepath.Clean(base) != base || base == "/" || strings.ContainsAny(base, " \t\n\\") {
		return FormatPlan{}, fmt.Errorf("%w: the mount base %q is not a plain absolute path", ErrUnsupported, base)
	}
	disks, err := h.List(ctx)
	if err != nil {
		return FormatPlan{}, err
	}
	for _, d := range disks {
		if d.Name != name {
			continue
		}
		if !d.Empty {
			return FormatPlan{}, fmt.Errorf("%w: %s", ErrNotEmpty, d.Reason)
		}
		if err := h.verifyBlank(ctx, d); err != nil {
			return FormatPlan{}, err
		}
		dir := filepath.Join(base, name)
		if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
			return FormatPlan{}, fmt.Errorf("%w: %s already has files in it", ErrNotEmpty, dir)
		}
		return FormatPlan{Disk: d, MountPath: dir, Fingerprint: d.Fingerprint(), Commands: []string{
			"mkfs.ext4 -q -L lr-" + name + " /dev/" + name,
			"mkdir -p " + dir,
			"add 'UUID=<new> " + dir + " ext4 defaults,nofail 0 2' to " + h.fstab,
			"mount " + dir,
		}}, nil
	}
	return FormatPlan{}, ErrUnknownDisk
}

// applyMu allows one format at a time.
var applyMu sync.Mutex

// Apply replans, checks the fingerprint and then formats and mounts the disk.
func (h *Formatter) Apply(ctx context.Context, name, base, fingerprint string) (FormatPlan, error) {
	applyMu.Lock()
	defer applyMu.Unlock()
	p, err := h.Plan(ctx, name, base)
	if err != nil {
		return FormatPlan{}, err
	}
	if p.Fingerprint != fingerprint {
		return FormatPlan{}, ErrChanged
	}
	dev := "/dev/" + name
	if _, err := h.run(ctx, "mkfs.ext4", "-q", "-L", "lr-"+name, dev); err != nil {
		return p, fmt.Errorf("hostdisk: format %s: %w", dev, err)
	}
	raw, err := h.run(ctx, "blkid", "-s", "UUID", "-o", "value", dev)
	uuid := strings.TrimSpace(string(raw))
	if err != nil || uuid == "" || strings.ContainsAny(uuid, " \n") {
		return p, fmt.Errorf("hostdisk: %s was formatted but its UUID cannot be read: %w", dev, err)
	}
	if err := os.MkdirAll(p.MountPath, 0o750); err != nil {
		return p, fmt.Errorf("hostdisk: create %s: %w", p.MountPath, err)
	}
	before, err := os.ReadFile(h.fstab) // #nosec G304 -- fixed fstab path
	if err != nil {
		return p, fmt.Errorf("hostdisk: read fstab: %w", err)
	}
	line := "UUID=" + uuid + " " + p.MountPath + " ext4 defaults,nofail 0 2\n"
	if len(before) > 0 && before[len(before)-1] != '\n' {
		line = "\n" + line
	}
	if err := writeFstab(h.fstab, append(append([]byte{}, before...), line...)); err != nil {
		return p, err
	}
	if _, err := h.run(ctx, "mount", p.MountPath); err != nil {
		return p, errors.Join(fmt.Errorf("hostdisk: mount %s: %w", p.MountPath, err), writeFstab(h.fstab, before))
	}
	return p, nil
}

// writeFstab replaces the file in one rename so a crash never leaves half of it.
func writeFstab(path string, content []byte) error {
	tmp := path + ".levelrail-tmp"
	if err := os.WriteFile(tmp, content, 0o644); err != nil { // #nosec G306 G703 -- fstab is world readable, the path is fixed
		return fmt.Errorf("hostdisk: write fstab: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("hostdisk: replace fstab: %w", err)
	}
	return nil
}
