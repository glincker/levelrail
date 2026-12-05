// Package lima renders and validates the Lima template for the managed VM.
package lima

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/vmruntime/guest"
)

// Defaults block (ADR 070 table). Nothing else in this package holds a limit.
const (
	DefaultMemoryMiB        = 3072
	DefaultCPUs             = 2
	DefaultDiskGiB          = 30
	DefaultMemoryMinMiB     = 2048
	DefaultMemoryMaxPercent = 50
	DefaultCPUMin           = 1
	DefaultDiskMinGiB       = 10
	DefaultDiskMaxGiB       = 1024
	DefaultDashboardGuest   = 8080
	DefaultIngressGuest     = 80
	minHostPort             = 1024
	// MinHostPort is the lowest host port the VM forwards.
	MinHostPort = minHostPort
	maxPort     = 65535
	percentMax  = 100
	// DefaultSharesMax seeds APP_VM_SHARES_MAX; SharesCeiling bounds any stored value.
	DefaultSharesMax = 8
	SharesCeiling    = 32
	shareRoot        = "/mnt/shares/"
	socketName       = "docker.sock"
	socketPathMax    = 104 // sun_path on macOS, with its NUL.
)

// Home subtrees that hold credentials; never shareable even read-only.
var sensitiveHomeDirs = []string{".ssh", ".aws", ".gnupg", ".kube", ".docker", ".config", ".azure", ".oci", ".password-store", ".gcloud", "Library", ".netrc", ".npmrc"}

// Folder names that hold secrets wherever they sit, such as a home copied to another disk.
var secretNames = map[string]bool{".ssh": true, ".aws": true, ".gnupg": true, ".kube": true, ".docker": true, ".azure": true, ".oci": true, ".password-store": true, ".gcloud": true, "keychains": true}

// System trees (lower case, macOS /private stripped): neither they, their parents' targets nor their contents are shareable.
var systemTrees = []string{"/system", "/library", "/etc", "/dev", "/proc", "/sys", "/run", "/boot", "/usr", "/bin", "/sbin", "/root", "/var/root", "/var/db", "/var/lib", "/var/run"}

// Broad parents refused as a whole; folders below them may be shared.
var broadDirs = map[string]bool{"/private": true, "/var": true, "/var/folders": true, "/tmp": true, "/users": true, "/home": true, "/volumes": true, "/mnt": true, "/media": true, "/opt": true, "/applications": true}

var guestShareRe = regexp.MustCompile(`^/mnt/shares/[A-Za-z0-9][A-Za-z0-9._-]*$`)

var guestNameUnsafe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Share is one explicit host folder exposed to the guest. It is always read-only.
type Share struct {
	HostPath  string
	GuestPath string // Defaults to DefaultGuestPath(HostPath).
}

// Settings is everything the template needs. Ports are host loopback ports.
type Settings struct {
	MemoryMiB          int
	CPUs               int
	DiskGiB            int
	DashboardPort      int
	IngressPort        int
	DashboardGuestPort int
	IngressGuestPort   int
	Shares             []Share
	SharesMax          int // Zero means Limits.SharesMax.
	// DockerSocketHostPath, when set, forwards the guest Docker socket there. Opt in only.
	DockerSocketHostPath string
	Sidecar              guest.Sidecar
	Guest                guest.Options
}

// DefaultSettings returns the ADR defaults with unset (zero) host ports.
func DefaultSettings() Settings {
	return Settings{
		MemoryMiB:          DefaultMemoryMiB,
		CPUs:               DefaultCPUs,
		DiskGiB:            DefaultDiskGiB,
		DashboardGuestPort: DefaultDashboardGuest,
		IngressGuestPort:   DefaultIngressGuest,
		Guest:              guest.DefaultOptions(),
	}
}

// Limits bounds Settings. HomeDir and DataDir guard the share check.
type Limits struct {
	MemoryMinMiB int
	MemoryMaxMiB int
	CPUMin       int
	CPUMax       int
	DiskMinGiB   int
	DiskMaxGiB   int
	HomeDir      string
	DataDir      string
	SharesMax    int
}

// DefaultLimits derives limits from the host. maxPercent comes from
// APP_VM_MEMORY_MAX_PERCENT and falls back to the ADR default when zero.
func DefaultLimits(hostMemoryMiB, hostCPUs, maxPercent int, homeDir, dataDir string) Limits {
	if maxPercent <= 0 {
		maxPercent = DefaultMemoryMaxPercent
	}
	if maxPercent > percentMax {
		maxPercent = percentMax
	}
	return Limits{
		MemoryMinMiB: DefaultMemoryMinMiB,
		MemoryMaxMiB: hostMemoryMiB * maxPercent / percentMax,
		CPUMin:       DefaultCPUMin,
		CPUMax:       hostCPUs,
		DiskMinGiB:   DefaultDiskMinGiB,
		DiskMaxGiB:   DefaultDiskMaxGiB,
		HomeDir:      homeDir,
		DataDir:      dataDir,
		SharesMax:    DefaultSharesMax,
	}
}

// Validate checks settings against limits. The first failure is returned.
func (s Settings) Validate(l Limits) error {
	if l.MemoryMaxMiB < l.MemoryMinMiB {
		return fmt.Errorf("host memory cap %d MiB is below the %d MiB floor", l.MemoryMaxMiB, l.MemoryMinMiB)
	}
	if s.MemoryMiB < l.MemoryMinMiB || s.MemoryMiB > l.MemoryMaxMiB {
		return fmt.Errorf("memory %d MiB outside %d to %d MiB", s.MemoryMiB, l.MemoryMinMiB, l.MemoryMaxMiB)
	}
	if s.CPUs < l.CPUMin || s.CPUs > l.CPUMax {
		return fmt.Errorf("cpus %d outside %d to %d", s.CPUs, l.CPUMin, l.CPUMax)
	}
	if s.DiskGiB < l.DiskMinGiB || s.DiskGiB > l.DiskMaxGiB {
		return fmt.Errorf("disk %d GiB outside %d to %d GiB", s.DiskGiB, l.DiskMinGiB, l.DiskMaxGiB)
	}
	if err := checkHostPort("dashboard", s.DashboardPort); err != nil {
		return err
	}
	if err := checkHostPort("ingress", s.IngressPort); err != nil {
		return err
	}
	if s.DashboardPort == s.IngressPort {
		return fmt.Errorf("dashboard and ingress host ports must differ")
	}
	for name, p := range map[string]int{"dashboard": s.DashboardGuestPort, "ingress": s.IngressGuestPort} {
		if p < 1 || p > maxPort {
			return fmt.Errorf("%s guest port %d out of range", name, p)
		}
	}
	if s.DashboardGuestPort == s.IngressGuestPort {
		return fmt.Errorf("dashboard and ingress guest ports must differ")
	}
	if err := s.validateSocket(); err != nil {
		return err
	}
	if err := s.validateShares(l); err != nil {
		return err
	}
	opts := s.guestOptions()
	if err := opts.Validate(); err != nil {
		return err
	}
	return s.Sidecar.Validate()
}

// guestOptions fills in what the guest baseline derives from the template settings.
func (s Settings) guestOptions() guest.Options {
	opts := s.Guest
	opts.ExpectedShares = len(s.Shares)
	opts.LoopbackRelayPorts = []int{s.DashboardGuestPort, s.IngressGuestPort}
	opts.DockerSocket = s.DockerSocketHostPath != ""
	return opts
}

func (s Settings) plain() bool { return len(s.Shares) == 0 && s.DockerSocketHostPath == "" }

// DockerSocketPath is where the host side socket of an instance lives, inside the private Lima home.
func DockerSocketPath(instanceDir string) string {
	return filepath.Join(instanceDir, "sock", socketName)
}

func (s Settings) validateSocket() error {
	p := s.DockerSocketHostPath
	if p == "" {
		return nil
	}
	// Lima expands templates in socket paths, so braces are refused.
	if !filepath.IsAbs(p) || filepath.Clean(p) != p || filepath.Base(p) != socketName || filepath.Base(filepath.Dir(p)) != "sock" ||
		!utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) || strings.Contains(p, "{{") ||
		// docker reads its --docker option as comma separated, quoted fields.
		strings.ContainsAny(p, `,"`) {
		return fmt.Errorf("docker socket path %q is not a socket inside an instance folder", p)
	}
	if len(p) >= socketPathMax {
		return fmt.Errorf("docker socket path %q is longer than the %d character unix socket limit", p, socketPathMax-1)
	}
	return nil
}

func checkHostPort(name string, p int) error {
	if p < minHostPort || p > maxPort {
		return fmt.Errorf("%s host port %d outside %d to %d", name, p, minHostPort, maxPort)
	}
	return nil
}

func (s Settings) validateShares(l Limits) error {
	limit := s.SharesMax
	if limit == 0 {
		limit = l.SharesMax
	}
	limit = min(limit, SharesCeiling)
	if len(s.Shares) > 0 && len(s.Shares) > limit {
		return fmt.Errorf("%d shared folders exceed the limit of %d", len(s.Shares), limit)
	}
	guests := map[string]bool{}
	var infos []os.FileInfo
	for _, sh := range s.Shares {
		if err := sh.validate(l); err != nil {
			return err
		}
		g := strings.ToLower(sh.guestPath())
		if guests[g] {
			return fmt.Errorf("two shares use guest path %s", sh.guestPath())
		}
		guests[g] = true
		fi, err := os.Stat(sh.HostPath)
		if err != nil {
			return fmt.Errorf("share %q: %w", sh.HostPath, err)
		}
		for _, other := range infos {
			if os.SameFile(fi, other) {
				return fmt.Errorf("share %q is listed twice", sh.HostPath)
			}
		}
		infos = append(infos, fi)
	}
	return nil
}

// DefaultGuestPath is /mnt/shares/<base name>, with unsafe characters replaced.
func DefaultGuestPath(hostPath string) string {
	name := strings.TrimLeft(guestNameUnsafe.ReplaceAllString(filepath.Base(hostPath), "-"), "._-")
	if name == "" {
		name = "share"
	}
	return shareRoot + name
}

func (sh Share) guestPath() string {
	if sh.GuestPath != "" {
		return sh.GuestPath
	}
	return DefaultGuestPath(sh.HostPath)
}

// resolve follows symlinks for the longest existing prefix, so a share that does
// not exist yet is still compared by its real parent. Case is folded.
func resolve(p string) string {
	rest := ""
	cur := filepath.Clean(p)
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			cur = r
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
	out := filepath.Join(cur, rest)
	// /var and /tmp are links into /private on macOS; make both spellings equal.
	if runtime.GOOS == "darwin" && strings.HasPrefix(out, "/private/") {
		out = strings.TrimPrefix(out, "/private")
	}
	// Fold case everywhere: stricter on case-sensitive disks, required on macOS.
	return strings.ToLower(out)
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// CheckHome refuses a Lima home that carries default.yaml or override.yaml: Lima
// merges them into every instance and override wins, so they could add mounts,
// wildcard forwards or agent forwarding. Call it before create and start.
func CheckHome(dir string) error {
	if dir == "" {
		return fmt.Errorf("lima home must be set to a private directory")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "_config"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		switch strings.ToLower(e.Name()) {
		case "default.yaml", "default.yml", "override.yaml", "override.yml":
			return fmt.Errorf("lima home %s contains _config/%s, which would be merged into the VM", dir, e.Name())
		}
	}
	return nil
}

// validate fails closed: anything that cannot be proven safe is refused. It runs
// again on every render, so a folder swapped for a symlink after add is caught.
func (sh Share) validate(l Limits) error {
	p := sh.HostPath
	if !filepath.IsAbs(p) || filepath.Clean(p) != p || p == string(filepath.Separator) {
		return fmt.Errorf("share %q must be a clean absolute path below the root", p)
	}
	// Lima expands templates in mount locations, so braces are refused too.
	if !utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) || strings.Contains(p, "{{") {
		return fmt.Errorf("share %q contains characters that are not allowed", p)
	}
	if g := sh.guestPath(); !guestShareRe.MatchString(g) {
		return fmt.Errorf("share guest path %q must be %s<name> using letters, digits, dot, dash or underscore", g, shareRoot)
	}
	if l.HomeDir == "" || l.DataDir == "" {
		return fmt.Errorf("share %q cannot be checked without the home and data directories", p)
	}
	if err := checkShareLocation(p, l); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return fmt.Errorf("share %q must be an existing folder (remove it with `vm share rm` if it is gone): %w", p, err)
	}
	if resolved != p {
		return fmt.Errorf("share %q goes through a symlink (it resolves to %q); share the real path", p, resolved)
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return fmt.Errorf("share %q: %w", p, err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("share %q is not a folder", p)
	}
	return checkShareIdentity(p, l)
}

func checkShareLocation(p string, l Limits) error {
	rp := resolve(p)
	if rp == "/" {
		return fmt.Errorf("share %q resolves to the root", p)
	}
	if broadDirs[rp] || filepath.Dir(rp) == "/volumes" {
		return fmt.Errorf("share %q is a whole volume or system parent folder", p)
	}
	for _, t := range systemTrees {
		if within(t, rp) || within(rp, t) {
			return fmt.Errorf("share %q touches a system directory (%s)", p, t)
		}
	}
	for _, part := range strings.Split(rp, string(filepath.Separator)) {
		if secretNames[part] {
			return fmt.Errorf("share %q is inside a credentials directory (%s)", p, part)
		}
	}
	// The home directory and any parent of it or of the data directory are off limits.
	home, data := resolve(l.HomeDir), resolve(l.DataDir)
	for _, guard := range []string{home, data} {
		if within(rp, guard) {
			return fmt.Errorf("share %q contains a protected directory (%s)", p, guard)
		}
	}
	if within(data, rp) {
		return fmt.Errorf("share %q is inside the VM data directory", p)
	}
	parent := filepath.Dir(home)
	if (parent == "/users" || parent == "/home") && within(parent, rp) && !within(home, rp) && !within(filepath.Join(parent, "shared"), rp) {
		return fmt.Errorf("share %q is inside another user's home", p)
	}
	secrets, err := secretPaths(l.HomeDir)
	if err != nil {
		return fmt.Errorf("share %q cannot be checked: %w", p, err)
	}
	for _, s := range secrets {
		// Both directions: a credentials folder may be a link into an ordinary one.
		if r := resolve(s); within(r, rp) || within(rp, r) {
			return fmt.Errorf("share %q overlaps a credentials directory (%s)", p, s)
		}
	}
	if rel, err := filepath.Rel(home, rp); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") && strings.HasPrefix(rel, ".") && rel != "." {
		return fmt.Errorf("share %q is inside a hidden home entry", p)
	}
	return nil
}

// secretPaths lists the known credential entries of home plus every hidden entry that is a symlink.
func secretPaths(home string) ([]string, error) {
	var out []string
	for _, d := range sensitiveHomeDirs {
		out = append(out, filepath.Join(home, d))
	}
	entries, err := os.ReadDir(home)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") && e.Type()&os.ModeSymlink != 0 {
			out = append(out, filepath.Join(home, e.Name()))
		}
	}
	return out, nil
}

// lineage returns the file info of p and each of its parents that exists.
func lineage(p string) ([]os.FileInfo, error) {
	var out []os.FileInfo
	for cur := filepath.Clean(p); ; cur = filepath.Dir(cur) {
		fi, err := os.Stat(cur)
		switch {
		case err == nil:
			out = append(out, fi)
		case !os.IsNotExist(err):
			return nil, err
		}
		if filepath.Dir(cur) == cur {
			return out, nil
		}
	}
}

// checkShareIdentity compares by file identity, which catches other spellings of
// the same folder (case, firmlinks) that string comparison misses.
func checkShareIdentity(p string, l Limits) error {
	up, err := lineage(p)
	if err != nil || len(up) == 0 {
		return fmt.Errorf("share %q cannot be checked: %w", p, err)
	}
	secrets, err := secretPaths(l.HomeDir)
	if err != nil {
		return fmt.Errorf("share %q cannot be checked: %w", p, err)
	}
	for _, g := range append([]string{l.HomeDir, l.DataDir}, secrets...) {
		guard, err := lineage(g)
		if err != nil {
			// macOS privacy controls can hide a folder even from stat; the path checks still apply.
			if os.IsPermission(err) {
				continue
			}
			return fmt.Errorf("share %q cannot be checked: %w", p, err)
		}
		for _, fi := range guard {
			if os.SameFile(up[0], fi) {
				return fmt.Errorf("share %q contains a protected directory (%s)", p, g)
			}
		}
		if g == l.HomeDir {
			continue
		}
		self, err := os.Stat(g)
		if err != nil {
			continue
		}
		for _, fi := range up {
			if os.SameFile(self, fi) {
				return fmt.Errorf("share %q is inside a protected directory (%s)", p, g)
			}
		}
	}
	if home, err := os.Stat(l.HomeDir); err == nil {
		for i, cur := 1, p; i < len(up); i, cur = i+1, filepath.Dir(cur) {
			if os.SameFile(up[i], home) && strings.HasPrefix(filepath.Base(cur), ".") {
				return fmt.Errorf("share %q is inside a hidden home entry", p)
			}
		}
	}
	return nil
}
