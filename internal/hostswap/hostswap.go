// Package hostswap reports a host's RAM and swap and plans an opt-in swapfile.
// Nothing here changes the host unless Apply is called with an explicit request.
package hostswap

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

const (
	// DefaultPath is where the helper creates its swapfile.
	DefaultPath = "/swapfile-levelrail"
	// FstabPath is the file the persistent entry is appended to.
	FstabPath = "/etc/fstab"
	mib       = int64(1) << 20
	// MaxSizeMB bounds a swapfile so a typo cannot fill the disk.
	MaxSizeMB = 262144
)

// allowedPrefixes are the only places a swapfile may live; tests extend it.
var allowedPrefixes = []string{"/var/", "/swapfile"}

// ValidatePath accepts only a clean absolute path under an allowed prefix with
// no character that could break an fstab line or an argv value.
func ValidatePath(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("swapfile path must be a clean absolute path")
	}
	for _, r := range path {
		if r <= ' ' || r == 0x7f || r == '\\' || r == '\'' || r == '"' || r == '#' || r == ';' {
			return errors.New("swapfile path contains a forbidden character")
		}
	}
	for _, p := range allowedPrefixes {
		if strings.HasPrefix(path, p) {
			return nil
		}
	}
	return errors.New("swapfile path must be under /var or start with /swapfile")
}

func validateSize(sizeMB int) error {
	if sizeMB <= 0 || sizeMB > MaxSizeMB {
		return fmt.Errorf("swapfile size must be between 1 and %d MiB", MaxSizeMB)
	}
	return nil
}

// State is what the host reports about memory and swap.
type State struct {
	Supported  bool     `json:"supported"`
	RAMBytes   int64    `json:"ram_bytes"`
	SwapBytes  int64    `json:"swap_bytes"`
	Swapfiles  []string `json:"swapfiles,omitempty"`
	Swappiness int      `json:"swappiness"` // -1 when unknown
}

// Read inspects root+"/proc"; pass "" for the live host.
func Read(root string) State {
	st := State{Swappiness: -1}
	if root == "" {
		if runtime.GOOS != "linux" {
			return st
		}
		// Join("", "proc") is a relative path, so the live host needs an explicit root.
		root = "/"
	}
	f, err := os.Open(filepath.Join(root, "proc", "meminfo")) // #nosec G304 -- fixed proc path
	if err != nil {
		return st
	}
	defer func() { _ = f.Close() }()
	st.Supported = true
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			st.RAMBytes = kb * 1024
		case "SwapTotal:":
			st.SwapBytes = kb * 1024
		}
	}
	st.Swapfiles = readSwapFiles(filepath.Join(root, "proc", "swaps"))
	b, err := os.ReadFile(filepath.Join(root, "proc", "sys", "vm", "swappiness")) // #nosec G304 -- fixed proc path
	if err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			st.Swappiness = n
		}
	}
	return st
}

func readSwapFiles(path string) []string {
	b, err := os.ReadFile(path) // #nosec G304 -- fixed proc path
	if err != nil {
		return nil
	}
	var out []string
	for i, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if i == 0 || len(fields) == 0 {
			continue
		}
		out = append(out, fields[0])
	}
	return out
}

// Summary is one plain sentence for doctor rows.
func (s State) Summary() string {
	swap := "no swap"
	if s.SwapBytes > 0 {
		swap = fmt.Sprintf("%d MiB swap", s.SwapBytes/mib)
		if len(s.Swapfiles) > 0 {
			swap += " (" + strings.Join(s.Swapfiles, ", ") + ")"
		}
	}
	wp := "swappiness unknown"
	if s.Swappiness >= 0 {
		wp = "swappiness " + strconv.Itoa(s.Swappiness)
	}
	return fmt.Sprintf("%d MiB RAM, %s, %s", s.RAMBytes/mib, swap, wp)
}

// Plan is the exact set of steps to add a swapfile.
type Plan struct {
	Path     string   `json:"path"`
	SizeMB   int      `json:"size_mb"`
	Commands []string `json:"commands"`
	Notes    []string `json:"notes,omitempty"`
}

// SizeMB resolves the swapfile size: a positive setting wins, otherwise the
// size matches RAM (the usual guidance for small hosts).
func SizeMB(setting int, ramBytes int64) int {
	if setting > 0 {
		return setting
	}
	return int(ramBytes / mib)
}

// BuildPlan refuses when any swap setup exists, the path is taken or free disk
// cannot hold the file twice over (the file plus room to keep running).
func BuildPlan(st State, path string, sizeMB int, freeBytes int64, fstab string) (Plan, error) {
	if path == "" {
		path = DefaultPath
	}
	if err := ValidatePath(path); err != nil {
		return Plan{}, err
	}
	switch {
	case !st.Supported:
		return Plan{}, errors.New("this host does not expose Linux memory data, so no swapfile plan can be made")
	case st.SwapBytes > 0 || len(st.Swapfiles) > 0:
		return Plan{}, errors.New("swap is already configured; leaving the existing setup alone")
	case sizeMB <= 0:
		return Plan{}, errors.New("swapfile size resolved to zero; set host.swap_size_mb or pass --size-mb")
	}
	if err := validateSize(sizeMB); err != nil {
		return Plan{}, err
	}
	if _, err := os.Lstat(path); err == nil {
		return Plan{}, fmt.Errorf("%s already exists; refusing to overwrite it", path)
	}
	if hasSwapEntry(fstab) {
		return Plan{}, fmt.Errorf("%s already lists a swap entry; leaving the existing setup alone", fstab)
	}
	need := int64(sizeMB) * mib * 2
	if freeBytes < need {
		return Plan{}, fmt.Errorf("not enough disk: %d MiB free, %d MiB needed (the file plus the same again as headroom)", freeBytes/mib, need/mib)
	}
	p := Plan{Path: path, SizeMB: sizeMB}
	p.Commands = []string{
		fmt.Sprintf("fallocate -l %dM %s", sizeMB, path),
		"chmod 600 " + path,
		"mkswap " + path,
		"swapon " + path,
		fmt.Sprintf("echo '%s none swap sw 0 0' >> %s", path, fstab),
	}
	if st.Swappiness >= 0 {
		p.Notes = append(p.Notes, fmt.Sprintf("vm.swappiness is %d and is left unchanged; lower it with sysctl only if you want swap used as a last resort", st.Swappiness))
	}
	return p, nil
}

func hasSwapEntry(fstab string) bool {
	b, err := os.ReadFile(fstab) // #nosec G304 -- caller-chosen fstab path
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && !strings.HasPrefix(f[0], "#") && f[2] == "swap" {
			return true
		}
	}
	return false
}

// applyMu keeps a second apply from removing the file the first one just made.
var applyMu sync.Mutex

type applier struct {
	goos  string
	euid  int
	run   func(ctx context.Context, argv ...string) ([]byte, error)
	write func(f *os.File, line string) error
}

// Apply runs the plan. It needs root on Linux; a failed step or fstab write leaves
// no swapfile and no fstab line.
func Apply(ctx context.Context, p Plan, fstab string) error {
	return applier{
		goos: runtime.GOOS,
		euid: os.Geteuid(),
		run: func(ctx context.Context, argv ...string) ([]byte, error) {
			return exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput() // #nosec G204 -- fixed argv, no shell
		},
		write: func(f *os.File, line string) error {
			if _, err := f.WriteString(line); err != nil {
				return err
			}
			return f.Sync()
		},
	}.apply(ctx, p, fstab)
}

func (a applier) apply(ctx context.Context, p Plan, fstab string) error {
	if a.goos != "linux" {
		return errors.New("applying a swapfile is only supported on Linux")
	}
	if a.euid != 0 {
		return errors.New("applying a swapfile needs root; rerun with sudo")
	}
	if err := ValidatePath(p.Path); err != nil {
		return err
	}
	if err := validateSize(p.SizeMB); err != nil {
		return err
	}
	applyMu.Lock()
	defer applyMu.Unlock()
	if _, err := os.Lstat(p.Path); err == nil {
		return fmt.Errorf("%s already exists; refusing to overwrite it", p.Path)
	}
	// Read and open first, so an unwritable fstab fails before anything changes.
	before, err := os.ReadFile(fstab) // #nosec G304 -- caller-chosen fstab path
	if err != nil {
		return fmt.Errorf("read %s: %w", fstab, err)
	}
	f, err := os.OpenFile(fstab, os.O_APPEND|os.O_WRONLY, 0) // #nosec G304 -- caller-chosen fstab path
	if err != nil {
		return fmt.Errorf("open %s for writing: %w", fstab, err)
	}
	defer func() { _ = f.Close() }()
	undo := func() {
		// A cancelled request must still clean up.
		_, _ = a.run(context.WithoutCancel(ctx), "swapoff", p.Path)
		_ = os.Remove(p.Path)
	}
	steps := [][]string{
		{"fallocate", "-l", strconv.Itoa(p.SizeMB) + "M", p.Path},
		{"chmod", "600", p.Path},
		{"mkswap", p.Path},
		{"swapon", p.Path},
	}
	for _, s := range steps {
		if out, err := a.run(ctx, s...); err != nil {
			undo()
			return fmt.Errorf("%s failed: %w: %s", s[0], err, strings.TrimSpace(string(out)))
		}
	}
	line := p.Path + " none swap sw 0 0\n"
	if len(before) > 0 && before[len(before)-1] != '\n' {
		line = "\n" + line
	}
	if err := a.write(f, line); err != nil {
		undo()
		if terr := os.Truncate(fstab, int64(len(before))); terr != nil {
			err = errors.Join(err, terr)
		}
		return fmt.Errorf("write the %s entry: %w", fstab, err)
	}
	return nil
}
