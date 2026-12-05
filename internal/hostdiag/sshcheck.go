package hostdiag

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Host hardening check ids and statuses.
const (
	CheckSSHPassword     = "ssh_password_login"
	CheckSSHRoot         = "ssh_root_login"
	CheckSecurityUpdates = "unattended_security_updates"

	HardeningPass    = "pass"
	HardeningFail    = "fail"
	HardeningUnknown = "unknown"

	FamilyDebian = "debian"
	FamilyRHEL   = "rhel"
)

// Reasons are stable codes so every client can word them itself.
const (
	ReasonUnsupportedOS     = "unsupported_os"
	ReasonUnsupportedDistro = "unsupported_distro"
	ReasonContainer         = "container"
	ReasonNoAccess          = "no_access"
	ReasonNotFound          = "config_not_found"
	ReasonUnparsed          = "config_not_parsed"
	ReasonStartupOptions    = "startup_options"
	ReasonMatchBlock        = "match_block"
	ReasonKbdInteractive    = "keyboard_interactive"
	ReasonAuthMethods       = "authentication_methods"
	ReasonDistroDefault     = "distro_default"
	ReasonEnabled           = "enabled"
	ReasonDisabled          = "disabled"
	ReasonNotInstalled      = "not_installed"
	ReasonTimerUnproven     = "timer_unproven"
	ReasonOriginsUnproven   = "security_origin_unproven"
)

// Read bounds: a config that exceeds any of them is unproven, never partly trusted.
const (
	maxConfigFile    = 64 << 10
	maxConfigFiles   = 64
	maxIncludeDepth  = 8
	maxDirEntries    = 256
	sshDir           = "/etc/ssh"
	sshMainConfig    = "/etc/ssh/sshd_config"
	sshDropInPattern = "/etc/ssh/sshd_config.d/*.conf"
)

// HardeningCheck is one verdict. Source is the file and line that decided it.
type HardeningCheck struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Value  string `json:"value,omitempty"`
	Source string `json:"source,omitempty"`
}

// HardeningReport is the state of the control plane host as read from disk.
type HardeningReport struct {
	Distro string           `json:"distro,omitempty"`
	Family string           `json:"family,omitempty"`
	DropIn bool             `json:"drop_in"`
	Checks []HardeningCheck `json:"checks"`
}

var distroFamilies = map[string]string{
	"debian": FamilyDebian, "ubuntu": FamilyDebian,
	"rhel": FamilyRHEL, "centos": FamilyRHEL, "rocky": FamilyRHEL, "almalinux": FamilyRHEL, "fedora": FamilyRHEL,
}

// CheckHardening reads this host's SSH and update configuration. It never writes or executes.
func CheckHardening() HardeningReport {
	// ref: 48963e0faafa
	return checkHardening("/", runtime.GOOS, os.Getenv("KUBERNETES_SERVICE_HOST") != "")
}

func unprovenReport(r HardeningReport, reason string) HardeningReport {
	r.Checks = nil
	for _, id := range []string{CheckSSHPassword, CheckSSHRoot, CheckSecurityUpdates} {
		r.Checks = append(r.Checks, HardeningCheck{ID: id, Status: HardeningUnknown, Reason: reason})
	}
	return r
}

func checkHardening(root, goos string, kube bool) HardeningReport {
	h := hostFiles{root: root}
	var r HardeningReport
	if goos != "linux" {
		return unprovenReport(r, ReasonUnsupportedOS)
	}
	if kube || h.inContainer() {
		return unprovenReport(r, ReasonContainer)
	}
	release, err := h.read(osReleasePath)
	if err != nil {
		release, err = h.read("/usr/lib/os-release")
	}
	if err != nil {
		return unprovenReport(r, ReasonUnsupportedDistro)
	}
	r.Distro = osReleaseID(release)
	if r.Family = distroFamilies[r.Distro]; r.Family == "" {
		return unprovenReport(r, ReasonUnsupportedDistro)
	}
	pw, rl, dropIn := h.sshChecks(r.Family)
	r.DropIn = dropIn
	r.Checks = []HardeningCheck{pw, rl, h.updatesCheck(r)}
	return r
}

const osReleasePath = "/etc/os-release"

func osReleaseID(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "ID="); ok {
			return strings.ToLower(strings.Trim(v, `"'`))
		}
	}
	return ""
}

// hostFiles resolves fixed host paths under root, which only tests change.
type hostFiles struct{ root string }

func (h hostFiles) at(p string) string { return filepath.Join(h.root, filepath.FromSlash(p)) }

var errTooLarge = errors.New("file exceeds the read bound")

func (h hostFiles) read(p string) (string, error) {
	info, err := os.Stat(h.at(p))
	if err != nil {
		return "", fmt.Errorf("stat %s: %w", p, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("read %s: not a regular file", p)
	}
	f, err := os.Open(h.at(p)) //nolint:gosec // fixed config paths and their includes, read only
	if err != nil {
		return "", fmt.Errorf("open %s: %w", p, err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxConfigFile+1))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", p, err)
	}
	if len(b) > maxConfigFile {
		return "", fmt.Errorf("read %s: %w", p, errTooLarge)
	}
	return string(b), nil
}

// glob matches the last path element only and, unlike filepath.Glob, reports an unreadable directory.
func (h hostFiles) glob(pattern string) ([]string, error) {
	dir, base := path.Split(pattern)
	if strings.ContainsAny(dir, "*?[") {
		return nil, fmt.Errorf("glob %s: wildcard directory", pattern)
	}
	if !strings.ContainsAny(base, "*?[") {
		if _, err := os.Stat(h.at(pattern)); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return []string{pattern}, nil
	}
	f, err := os.Open(h.at(dir)) //nolint:gosec // directory named by a host config file, listed only
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", dir, err)
	}
	defer func() { _ = f.Close() }()
	names, err := f.Readdirnames(maxDirEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("list %s: %w", dir, err)
	}
	if len(names) > maxDirEntries {
		return nil, fmt.Errorf("list %s: %w", dir, errTooLarge)
	}
	slices.Sort(names)
	var out []string
	for _, n := range names {
		ok, err := path.Match(base, n)
		if err != nil {
			return nil, fmt.Errorf("glob %s: %w", pattern, err)
		}
		if ok && (!strings.HasPrefix(n, ".") || strings.HasPrefix(base, ".")) {
			out = append(out, dir+n)
		}
	}
	return out, nil
}

// inContainer is true whenever the files read here may not be the host's own.
func (h hostFiles) inContainer() bool {
	for _, p := range []string{"/.dockerenv", "/run/.containerenv", "/run/systemd/container"} {
		if _, err := os.Stat(h.at(p)); err == nil {
			return true
		}
	}
	// Every supported distro boots systemd, so any other PID 1 means this is not provably the host.
	comm, err := h.read("/proc/1/comm")
	return err != nil || strings.TrimSpace(comm) != "systemd"
}

type sshValue struct {
	value, source string
	tainted       bool
}

type sshState struct {
	global  map[string]sshValue
	matched map[string][]sshValue
	// matchAll holds values under "Match all", which override the global ones.
	matchAll map[string][]sshValue
	files    int
	tainted  bool
	sawMatch bool
	dropIn   bool
}

var sshKeywords = map[string]string{
	"passwordauthentication": "passwordauthentication", "permitrootlogin": "permitrootlogin",
	"kbdinteractiveauthentication": "kbdinteractiveauthentication", "challengeresponseauthentication": "kbdinteractiveauthentication",
	"usepam": "usepam", "authenticationmethods": "authenticationmethods",
}

// sshFields splits a config line, accepting "Key value", "Key=value", quotes and trailing comments.
func sshFields(line string) (string, []string) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", nil
	}
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return strings.ToLower(line), nil
	}
	key, rest := strings.ToLower(line[:i]), strings.TrimSpace(line[i:])
	rest = strings.TrimPrefix(rest, "=")
	var args []string
	for _, f := range strings.Fields(rest) {
		if f[0] == '#' {
			break
		}
		args = append(args, strings.Trim(f, `"`))
	}
	return key, args
}

type matchScope int

const (
	scopeGlobal matchScope = iota
	scopeMatch
	scopeMatchAll
)

// parse follows sshd: first global value wins, Include expands in place, and a
// Match opened in an included file ends with that file.
func (s *sshState) parse(h hostFiles, file string, scope matchScope, depth int) error {
	if s.files++; s.files > maxConfigFiles || depth > maxIncludeDepth {
		return fmt.Errorf("parse %s: %w", file, errTooLarge)
	}
	text, err := h.read(file)
	if err != nil {
		return err
	}
	for n, line := range strings.Split(text, "\n") {
		key, args := sshFields(line)
		switch key {
		case "":
		case "match":
			s.sawMatch = true
			scope = scopeMatch
			if len(args) == 1 && strings.EqualFold(args[0], "all") {
				scope = scopeMatchAll
			}
		case "include":
			if len(args) == 0 {
				return fmt.Errorf("parse %s: empty include", file)
			}
			for _, pattern := range args {
				if !path.IsAbs(pattern) {
					pattern = path.Join(sshDir, pattern)
				}
				if pattern == sshDropInPattern && scope == scopeGlobal && depth == 0 {
					s.dropIn = true
				}
				files, err := h.glob(pattern)
				if err != nil {
					return err
				}
				for _, f := range files {
					before := s.sawMatch
					s.sawMatch = false
					if err := s.parse(h, f, scope, depth+1); err != nil {
						return err
					}
					// Older sshd releases differ on whether that Match leaks to the parent.
					if s.sawMatch && scope == scopeGlobal {
						s.tainted = true
					}
					s.sawMatch = s.sawMatch || before
				}
			}
		default:
			name, ok := sshKeywords[key]
			if !ok {
				continue
			}
			if len(args) == 0 {
				return fmt.Errorf("parse %s: %s has no value", file, key)
			}
			v := sshValue{value: strings.ToLower(strings.Join(args, " ")), source: fmt.Sprintf("%s:%d", file, n+1), tainted: s.tainted}
			switch scope {
			case scopeMatch:
				s.matched[name] = append(s.matched[name], v)
			case scopeMatchAll:
				s.matchAll[name] = append(s.matchAll[name], v)
			default:
				if _, set := s.global[name]; !set {
					s.global[name] = v
				}
			}
		}
	}
	return nil
}

// startupOverrides reports daemon flags that could override the files parsed here.
func (h hostFiles) startupOverrides() (bool, error) {
	for _, p := range []string{"/etc/default/ssh", "/etc/sysconfig/sshd"} {
		text, err := h.read(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		for _, line := range strings.Split(text, "\n") {
			k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
			if ok && !strings.HasPrefix(k, "#") && (k == "SSHD_OPTS" || k == "OPTIONS" || k == "CRYPTO_POLICY") {
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				if strings.Contains(v, "-o") || strings.Contains(v, "-f") {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func readFailureReason(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return ReasonNoAccess
	case errors.Is(err, fs.ErrNotExist):
		return ReasonNotFound
	}
	return ReasonUnparsed
}

func (h hostFiles) sshChecks(family string) (HardeningCheck, HardeningCheck, bool) {
	s := &sshState{global: map[string]sshValue{}, matched: map[string][]sshValue{}, matchAll: map[string][]sshValue{}}
	reason := ""
	if err := s.parse(h, sshMainConfig, scopeGlobal, 0); err != nil {
		reason = readFailureReason(err)
	} else if over, err := h.startupOverrides(); err != nil {
		reason = readFailureReason(err)
	} else if over {
		reason = ReasonStartupOptions
	}
	if reason != "" {
		return HardeningCheck{ID: CheckSSHPassword, Status: HardeningUnknown, Reason: reason},
			HardeningCheck{ID: CheckSSHRoot, Status: HardeningUnknown, Reason: reason}, s.dropIn
	}
	return s.passwordCheck(), s.rootCheck(family), s.dropIn
}

// judge turns one keyword into a verdict; safe reports whether a value is hardened.
func (s *sshState) judge(id, keyword, fallback string, safe func(string) (bool, bool)) HardeningCheck {
	v, set := s.global[keyword]
	if !set {
		v = sshValue{value: fallback, tainted: s.tainted}
	}
	c := HardeningCheck{ID: id, Status: HardeningUnknown, Value: v.value, Source: v.source}
	ok, valid := safe(v.value)
	switch {
	case !valid || v.tainted:
		c.Reason = ReasonUnparsed
		return c
	case ok:
		c.Status = HardeningPass
	default:
		c.Status = HardeningFail
	}
	for _, m := range s.matchAll[keyword] {
		if mok, mvalid := safe(m.value); !mvalid || mok != ok {
			return HardeningCheck{ID: id, Status: HardeningUnknown, Reason: ReasonMatchBlock, Value: m.value, Source: m.source}
		}
	}
	if ok {
		for _, m := range s.matched[keyword] {
			if mok, mvalid := safe(m.value); !mvalid || !mok {
				return HardeningCheck{ID: id, Status: HardeningUnknown, Reason: ReasonMatchBlock, Value: m.value, Source: m.source}
			}
		}
	}
	return c
}

func yesNo(v string) (bool, bool) { return v == "no", v == "yes" || v == "no" }

func (s *sshState) usesAuthMethods() bool {
	_, g := s.global["authenticationmethods"]
	return g || len(s.matched["authenticationmethods"]) > 0 || len(s.matchAll["authenticationmethods"]) > 0
}

func (s *sshState) passwordCheck() HardeningCheck {
	c := s.judge(CheckSSHPassword, "passwordauthentication", "yes", yesNo)
	if c.Status != HardeningUnknown && s.usesAuthMethods() {
		return HardeningCheck{ID: c.ID, Status: HardeningUnknown, Reason: ReasonAuthMethods}
	}
	if c.Status != HardeningPass {
		return c
	}
	// With PAM, keyboard-interactive can still prompt for the account password.
	kbd := s.judge(c.ID, "kbdinteractiveauthentication", "yes", yesNo)
	pam := s.judge(c.ID, "usepam", "yes", yesNo)
	if kbd.Status != HardeningPass && pam.Status != HardeningPass {
		kbd.Status, kbd.Reason = HardeningUnknown, ReasonKbdInteractive
		return kbd
	}
	return c
}

func (s *sshState) rootCheck(family string) HardeningCheck {
	fallback := "prohibit-password"
	// RHEL family releases have shipped a patched default, so unset proves nothing there.
	if family == FamilyRHEL {
		fallback = ""
	}
	c := s.judge(CheckSSHRoot, "permitrootlogin", fallback, func(v string) (bool, bool) {
		switch v {
		case "no", "prohibit-password", "without-password", "forced-commands-only":
			return true, true
		case "yes":
			return false, true
		}
		return false, false
	})
	if c.Value == "" && c.Status == HardeningUnknown {
		c.Reason = ReasonDistroDefault
	}
	return c
}
