package hostdiag

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Prune schedule scan outcomes. Anything not fully readable is unknown, never clean.
const (
	PruneScanClean   = "clean"
	PruneScanFound   = "found"
	PruneScanUnknown = "unknown"
)

const (
	pruneScanMaxFileBytes = 256 << 10
	pruneScanMaxFiles     = 500
	pruneScanOSLinux      = "linux"
	timerSuffix           = ".timer"
	serviceSuffix         = ".service"
)

// The closed list of paths the scan may read, relative to the host root.
var (
	pruneCronFiles = []string{"etc/crontab", "var/spool/cron/crontabs/root", "var/spool/cron/root"}
	pruneCronDirs  = []string{"etc/cron.d", "etc/cron.hourly", "etc/cron.daily", "etc/cron.weekly", "etc/cron.monthly"}
	pruneUnitDirs  = []string{"etc/systemd/system", "usr/local/lib/systemd/system"}
	containerMarks = []string{".dockerenv", "run/.containerenv"}
)

// PruneFinding is a scheduled prune. Command is rebuilt from known words only:
// the source line may hold secrets and is never returned.
type PruneFinding struct {
	Path    string `json:"path"`
	Command string `json:"command"`
}

// PruneScan is the outcome of reading the host's schedules.
type PruneScan struct {
	Status   string         `json:"status"`
	Findings []PruneFinding `json:"findings"`
	Unread   []string       `json:"unread,omitempty"`
	Reason   string         `json:"reason,omitempty"`
}

// PruneScanConfig locates the host filesystem. Root is "/" outside tests.
type PruneScanConfig struct {
	Root string
	GOOS string
}

type pruneScanner struct {
	root    string
	allowed []string
	files   int
	out     PruneScan
}

// ScanPruneSchedules reads cron files and systemd timers for docker prune commands
// that can remove kept images or their holders. It never writes anything.
func ScanPruneSchedules(cfg PruneScanConfig) PruneScan {
	// ref: 48096fcf22b1
	s := &pruneScanner{root: cfg.Root, out: PruneScan{Status: PruneScanUnknown, Findings: []PruneFinding{}}}
	if s.root == "" {
		s.root = string(filepath.Separator)
	}
	if cfg.GOOS != pruneScanOSLinux {
		s.out.Reason = "host schedules are only read on Linux"
		return s.out
	}
	for _, m := range containerMarks {
		if _, err := os.Lstat(filepath.Join(s.root, m)); err == nil {
			s.out.Reason = "the control plane runs in a container and cannot see the host's schedules"
			return s.out
		}
	}
	if resolved, err := filepath.EvalSymlinks(s.root); err == nil {
		s.root = resolved
	}
	for _, d := range append(append([]string{}, pruneCronDirs...), pruneUnitDirs...) {
		s.allowed = append(s.allowed, filepath.Join(s.root, d)+string(filepath.Separator))
	}
	for _, f := range pruneCronFiles {
		s.allowed = append(s.allowed, filepath.Join(s.root, f))
		s.file(f)
	}
	for _, d := range pruneCronDirs {
		for _, name := range s.list(d) {
			s.file(filepath.Join(d, name))
		}
	}
	for _, d := range pruneUnitDirs {
		for _, name := range s.list(d) {
			if strings.HasSuffix(name, timerSuffix) {
				s.timer(d, name)
			}
		}
	}
	sort.Slice(s.out.Findings, func(i, j int) bool {
		a, b := s.out.Findings[i], s.out.Findings[j]
		return a.Path+"\x00"+a.Command < b.Path+"\x00"+b.Command
	})
	switch {
	case len(s.out.Findings) > 0:
		s.out.Status = PruneScanFound
	case len(s.out.Unread) > 0:
		s.out.Reason = "some schedule files could not be read"
	default:
		s.out.Status = PruneScanClean
	}
	return s.out
}

func (s *pruneScanner) hostPath(rel string) string {
	return string(filepath.Separator) + filepath.ToSlash(rel)
}

func (s *pruneScanner) unread(rel string) {
	s.out.Unread = append(s.out.Unread, s.hostPath(rel))
}

func (s *pruneScanner) list(rel string) []string {
	entries, err := os.ReadDir(filepath.Join(s.root, rel))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.unread(rel)
		}
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// read returns a listed file's content. A symlink leading outside the listed paths is not followed.
func (s *pruneScanner) read(rel string) (string, bool) {
	full := filepath.Join(s.root, rel)
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.unread(rel)
		}
		return "", false
	}
	// A masked unit points at the null device and runs nothing.
	if resolved == os.DevNull {
		return "", false
	}
	inside := false
	for _, a := range s.allowed {
		if resolved == a || (strings.HasSuffix(a, string(filepath.Separator)) && strings.HasPrefix(resolved, a)) {
			inside = true
		}
	}
	info, err := os.Lstat(resolved)
	if !inside || err != nil || !info.Mode().IsRegular() || s.files >= pruneScanMaxFiles || info.Size() > pruneScanMaxFileBytes {
		s.unread(rel)
		return "", false
	}
	s.files++
	f, err := os.Open(resolved) //nolint:gosec // resolved is confined to the fixed schedule paths above
	if err != nil {
		s.unread(rel)
		return "", false
	}
	defer func() { _ = f.Close() }()
	body, err := io.ReadAll(io.LimitReader(f, pruneScanMaxFileBytes))
	if err != nil {
		s.unread(rel)
		return "", false
	}
	return string(body), true
}

func (s *pruneScanner) file(rel string) {
	if body, ok := s.read(rel); ok {
		s.match(rel, body)
	}
}

// timer scans the timer's service, looked up in the listed unit directories only.
func (s *pruneScanner) timer(dir, name string) {
	body, ok := s.read(filepath.Join(dir, name))
	if !ok {
		return
	}
	unit := strings.TrimSuffix(name, timerSuffix) + serviceSuffix
	sc := bufio.NewScanner(strings.NewReader(body))
	for sc.Scan() {
		if v, found := strings.CutPrefix(strings.TrimSpace(sc.Text()), "Unit="); found {
			unit = filepath.Base(strings.TrimSpace(v))
		}
	}
	for _, d := range pruneUnitDirs {
		rel := filepath.Join(d, unit)
		if _, err := os.Lstat(filepath.Join(s.root, rel)); err == nil {
			s.file(rel)
			return
		}
	}
}

var pruneCommandRe = regexp.MustCompile(`\bdocker(?:\s+(?:-H|--host|--context)(?:\s+|=)\S+)?\s+(system|image|container)\s+prune\b([^;&|<>#\n]*)`)

var shortFlagsRe = regexp.MustCompile(`^-[af]+$`)

func (s *pruneScanner) match(rel, body string) {
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(body, "\\\n", " "), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		for _, m := range pruneCommandRe.FindAllStringSubmatch(line, -1) {
			cmd, risky := pruneCommand(m[1], m[2])
			if risky && !seen[cmd] {
				seen[cmd] = true
				s.out.Findings = append(s.out.Findings, PruneFinding{Path: s.hostPath(rel), Command: cmd})
			}
		}
	}
}

// pruneCommand rebuilds a match from known flags. A dangling only image prune harms nothing.
func pruneCommand(noun, rest string) (string, bool) {
	words := []string{"docker", noun, "prune"}
	all := false
	for _, w := range strings.Fields(rest) {
		w = strings.Trim(w, `"'()`)
		switch {
		case w == "--all" || w == "--force" || w == "--volumes":
		case shortFlagsRe.MatchString(w):
		default:
			continue
		}
		all = all || w == "--all" || (shortFlagsRe.MatchString(w) && strings.Contains(w, "a"))
		words = append(words, w)
	}
	return strings.Join(words, " "), noun != "image" || all
}
