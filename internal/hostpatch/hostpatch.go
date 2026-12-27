// Package hostpatch builds and runs the fixed OS update commands used on the control plane host and on nodes.
package hostpatch

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/secretmask"
)

// Package is one upgradable OS package.
type Package struct {
	Name             string `json:"name"`
	CurrentVersion   string `json:"current_version,omitempty"`
	NewVersion       string `json:"new_version"`
	Source           string `json:"source,omitempty"`
	Security         bool   `json:"security"`
	Kernel           bool   `json:"kernel"`
	ContainerRuntime bool   `json:"container_runtime"`
}

// Package managers, fixed binaries and the reboot marker.
const (
	ManagerAPT          = "apt"
	ManagerDNF          = "dnf"
	ManagerYUM          = "yum"
	AptRebootMarkerPath = "/var/run/reboot-required"
	BinAptGet           = "/usr/bin/apt-get"
	BinDNF              = "/usr/bin/dnf"
	BinYUM              = "/usr/bin/yum"
	BinSystemdRun       = "/usr/bin/systemd-run"
	BinSystemctl        = "/usr/bin/systemctl"
	BinJournalctl       = "/usr/bin/journalctl"
	BinShutdown         = "/sbin/shutdown"
)

var (
	// ErrNoManager means the host has no supported package manager.
	ErrNoManager = errors.New("no supported package manager (apt, dnf or yum) on this host")
	// PackageName accepts Debian and RPM package names; anything else is dropped, never passed to argv.
	PackageName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._:~-]*$`)
	packageVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._:~-]*$`)
	// RPM versions may carry "^" (snapshot ordering); argv never reaches a shell, so it is safe to pass.
	rpmVersion     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._:~^-]*$`)
	aptInstLine    = regexp.MustCompile(`^Inst (\S+) (?:\[([^\]]+)\] )?\((\S+) (.*?)(?: \[[^\]]*\])?\)`)
	unitNameUnsafe = regexp.MustCompile(`[^a-z0-9-]`)
)

// ChildEnv is the whole child environment: the parent env may hold the master key or LD_ vars.
func ChildEnv() []string {
	// ref: 73101ba72ae8
	return []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive",
		"APT_LISTCHANGES_FRONTEND=none", "NEEDRESTART_MODE=l", "NEEDRESTART_SUSPEND=1"}
}

// DetectManager mirrors HostPatchCollector's order so preview and status agree on one manager.
func DetectManager(r Runner) (string, string, error) {
	for _, m := range [][2]string{{ManagerAPT, BinAptGet}, {ManagerDNF, BinDNF}, {ManagerYUM, BinYUM}} {
		if r.FileExists(m[1]) {
			return m[0], m[1], nil
		}
	}
	return "", "", ErrNoManager
}

// Simulate lists every upgradable package without changing the host.
func Simulate(ctx context.Context, r Runner, manager, bin string, refresh bool) ([]Package, error) {
	switch manager {
	case ManagerAPT:
		if refresh {
			if out, code, err := r.Run(ctx, nil, bin, "update", "-q"); err != nil || code != 0 {
				return nil, fmt.Errorf("apt-get update failed (exit %d): %w: %s", code, err, LastLines(string(out), 5))
			}
		}
		out, code, err := r.Run(ctx, nil, bin, "-s", "-q", "upgrade")
		if err != nil || code != 0 {
			return nil, fmt.Errorf("apt-get -s upgrade failed (exit %d): %w: %s", code, err, LastLines(string(out), 5))
		}
		return ParseAptSimulation(string(out)), nil
	case ManagerDNF, ManagerYUM:
		args := []string{"-q", "check-update"}
		if refresh {
			args = append(args, "--refresh")
		}
		all, err := dnfCheckUpdate(ctx, r, bin, args)
		if err != nil {
			return nil, err
		}
		sec, err := dnfCheckUpdate(ctx, r, bin, append(args, "--security"))
		if err != nil {
			return nil, err
		}
		secure := map[string]bool{}
		for _, p := range sec {
			secure[p.Name] = true
		}
		for i := range all {
			all[i].Security = secure[all[i].Name]
		}
		return all, nil
	}
	return nil, ErrNoManager
}

// dnfCheckUpdate treats exit 100 as "updates available", the documented dnf and yum signal.
func dnfCheckUpdate(ctx context.Context, r Runner, bin string, args []string) ([]Package, error) {
	out, code, err := r.Run(ctx, nil, bin, args...)
	if err != nil || (code != 0 && code != 100) {
		return nil, fmt.Errorf("%s check-update failed (exit %d): %w: %s", bin, code, err, LastLines(string(out), 5))
	}
	return ParseCheckUpdate(string(out)), nil
}

// ParseAptSimulation reads "Inst name [old] (new origin [arch])" lines of apt-get -s output.
func ParseAptSimulation(out string) []Package {
	var pkgs []Package
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		m := aptInstLine.FindStringSubmatch(strings.TrimSpace(sc.Text()))
		if m == nil || !PackageName.MatchString(m[1]) || !packageVersion.MatchString(m[3]) {
			continue
		}
		p := Package{Name: m[1], CurrentVersion: m[2], NewVersion: m[3], Source: m[4]}
		p.Security = strings.Contains(m[4], "-security") || strings.Contains(m[4], "/updates")
		classify(&p)
		pkgs = append(pkgs, p)
	}
	return pkgs
}

// ParseCheckUpdate reads "name.arch version repo" rows and stops at the obsoletes section.
func ParseCheckUpdate(out string) []Package {
	var pkgs []Package
	sc := bufio.NewScanner(strings.NewReader(out))
	wrapped := ""
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "Obsoleting") || strings.HasPrefix(line, "Security:") {
			break
		}
		f := strings.Fields(line)
		// yum wraps a long name onto its own line; dropping it would hide the update.
		if wrapped != "" && len(f) == 2 {
			f = append([]string{wrapped}, f...)
		}
		wrapped = ""
		if len(f) == 1 && strings.Contains(f[0], ".") {
			wrapped = f[0]
		}
		if len(f) != 3 || !strings.Contains(f[0], ".") || !PackageName.MatchString(f[0]) || !rpmVersion.MatchString(f[1]) {
			continue
		}
		p := Package{Name: f[0], NewVersion: f[1], Source: f[2]}
		classify(&p)
		pkgs = append(pkgs, p)
	}
	return pkgs
}

var archSuffixes = []string{".x86_64", ".aarch64", ".noarch", ".i686", ".armv7hl", ".ppc64le", ".s390x"}

func splitArch(name string) (base, arch string) {
	for _, a := range archSuffixes {
		if strings.HasSuffix(name, a) {
			return strings.TrimSuffix(name, a), a
		}
	}
	return name, ""
}

func classify(p *Package) {
	base, _ := splitArch(p.Name)
	for _, k := range []string{"linux-image", "linux-headers", "linux-modules", "linux-generic", "linux-virtual", "linux-firmware"} {
		if strings.HasPrefix(base, k) {
			p.Kernel = true
		}
	}
	if base == "kernel" || strings.HasPrefix(base, "kernel-") {
		p.Kernel = true
	}
	for _, k := range []string{"docker", "containerd", "runc", "moby"} {
		if base == k || strings.HasPrefix(base, k+"-") || strings.HasPrefix(base, k+".") {
			p.ContainerRuntime = true
		}
	}
}

// SplitPlan picks what an apply installs; kernel and container runtime packages wait for include_all.
func SplitPlan(all []Package, includeAll bool) (apply, held []Package, otherAvailable int) {
	apply, held = []Package{}, []Package{}
	for _, p := range all {
		if !includeAll && !p.Security {
			otherAvailable++
			continue
		}
		if !includeAll && (p.Kernel || p.ContainerRuntime) {
			held = append(held, p)
			continue
		}
		apply = append(apply, p)
	}
	return apply, held, otherAvailable
}

// Fingerprint binds a preview to its exact package list, so a changed host rejects the apply.
func Fingerprint(manager string, includeAll bool, apply, held []Package) string {
	lines := []string{manager, "all=" + strconv.FormatBool(includeAll)}
	for _, p := range apply {
		lines = append(lines, "a "+p.Name+"="+p.NewVersion)
	}
	for _, p := range held {
		lines = append(lines, "h "+p.Name+"="+p.NewVersion)
	}
	sort.Strings(lines[2:])
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

// InstallArgv pins every package to its previewed version, so nothing outside the preview changes.
func InstallArgv(manager, bin string, pkgs []Package) []string {
	specs := make([]string, 0, len(pkgs))
	for _, p := range pkgs {
		if !PackageName.MatchString(p.Name) || !versionOK(manager, p.NewVersion) {
			continue
		}
		if manager == ManagerAPT {
			specs = append(specs, p.Name+"="+p.NewVersion)
			continue
		}
		base, arch := splitArch(p.Name)
		specs = append(specs, base+"-"+p.NewVersion+arch)
	}
	if manager == ManagerAPT {
		args := []string{bin, "install", "--only-upgrade", "--no-remove", "-y", "-q",
			"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold"}
		return append(args, specs...)
	}
	return append([]string{bin, "-y", "-q", "upgrade"}, specs...)
}

// UnitName is the transient systemd unit an install runs in.
func UnitName(shortName, runID string) string {
	return Stem(shortName) + "-patch-" + unitNameUnsafe.ReplaceAllString(strings.ToLower(runID), "")
}

// Stem is the unit name prefix derived from a short name.
func Stem(shortName string) string {
	if stem := unitNameUnsafe.ReplaceAllString(strings.ToLower(shortName), ""); stem != "" {
		return stem
	}
	return "os"
}

func versionOK(manager, v string) bool {
	if manager == ManagerAPT {
		return packageVersion.MatchString(v)
	}
	return rpmVersion.MatchString(v)
}

// SystemdRunArgv starts the install detached: a docker restart cannot take dpkg down with its parent.
func SystemdRunArgv(unit, desc string, install []string) []string {
	args := []string{"--unit=" + unit, "--description=" + desc, "--quiet", "-p", "RemainAfterExit=yes"}
	for _, kv := range ChildEnv() {
		args = append(args, "--setenv="+kv)
	}
	return append(append(args, "--"), install...)
}

// UnitState is what systemctl reports about an install unit.
type UnitState struct {
	Done     bool
	Lost     bool
	ExitCode int
}

// ParseUnitShow reads "systemctl show" key=value output for the transient unit.
func ParseUnitShow(out string) UnitState {
	kv := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			kv[k] = v
		}
	}
	code, _ := strconv.Atoi(kv["ExecMainStatus"])
	switch {
	case kv["ActiveState"] == "failed", kv["ActiveState"] == "active" && kv["SubState"] == "exited":
		// A failed unit or a non-success Result is never a success, whatever ExecMainStatus says.
		if code == 0 && (kv["ActiveState"] == "failed" || kv["Result"] != "success") {
			code = -1
		}
		return UnitState{Done: true, ExitCode: code}
	case kv["ActiveState"] == "inactive" && kv["LoadState"] != "loaded":
		return UnitState{Done: true, Lost: true, ExitCode: -1}
	}
	return UnitState{}
}

// MaskOutput hides credentials in command output.
func MaskOutput(s string) string {
	return secretmask.RedactText(s)
}

// LastLines returns the masked last n lines.
func LastLines(s string, n int) string {
	// Masked before the cut: a key block split by it would no longer match.
	lines := strings.Split(strings.TrimRight(MaskOutput(s), "\n"), "\n")
	if n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
