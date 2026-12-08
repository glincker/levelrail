// Package containerdiff classifies the files a running container changed
// relative to its image. It works on paths and file modes, never contents.
package containerdiff

import (
	"context"
	"io/fs"
	"math/rand/v2"
	"path"
	"slices"
	"strings"
)

// Change kinds as the Engine reports them.
const (
	KindAdded    = "added"
	KindModified = "modified"
	KindDeleted  = "deleted"
)

// Change is one changed path.
type Change struct {
	Path string
	Kind string
}

// FileStat is the metadata of one path. LinkTarget is set for symlinks.
type FileStat struct {
	Mode       fs.FileMode
	LinkTarget string
}

// Layout is what the container's configuration says about its filesystem.
type Layout struct {
	Mounts     []string
	WorkingDir string
}

// Reason says why a change is flagged.
type Reason string

// Reasons a change is flagged.
const (
	ReasonSystemBinary  Reason = "system_binary"
	ReasonSystemLibrary Reason = "system_library"
	ReasonCredential    Reason = "credential_file" //nolint:gosec // a reason label, not a secret
	ReasonScheduledJob  Reason = "scheduled_job"
	ReasonExecutable    Reason = "executable"
	ReasonSetuid        Reason = "setuid"
	ReasonSymlink       Reason = "symlink"
	ReasonModifiedFile  Reason = "modified_file"
	ReasonAddedCode     Reason = "added_code"
)

// Entry is one changed path.
type Entry struct {
	Path       string   `json:"path"`
	Kind       string   `json:"kind"`
	Suspicious bool     `json:"suspicious"`
	Reasons    []Reason `json:"reasons"`
}

// Limits bounds one container's analysis.
type Limits struct {
	MaxEntries int
	MaxStats   int
	MaxChanges int
	// CodeRoots are checked for added code when the image sets no working directory.
	CodeRoots []string
}

// Report is the classification of one container's changes. Noise entries that
// are not flagged are only counted, since their file names can carry session ids.
type Report struct {
	Total      int     `json:"total"`
	Suspicious int     `json:"suspicious"`
	Noise      int     `json:"noise"`
	Omitted    int     `json:"omitted"`
	Unchecked  int     `json:"unchecked"`
	Truncated  bool    `json:"truncated"`
	Entries    []Entry `json:"entries"`
}

// StatFunc returns the metadata of one path inside the container.
type StatFunc func(ctx context.Context, path string) (FileStat, error)

var (
	noiseDirs = []string{"/tmp", "/var/tmp", "/dev/shm", "/run", "/var/run", "/var/log", "/var/cache", "/proc", "/sys", "/dev"}

	binaryDirs  = []string{"/bin", "/sbin", "/usr/bin", "/usr/sbin", "/usr/local/bin", "/usr/local/sbin"}
	libraryDirs = []string{"/lib", "/lib32", "/lib64", "/usr/lib", "/usr/lib32", "/usr/lib64", "/usr/local/lib", "/etc/ld.so.preload", "/etc/ld.so.conf", "/etc/ld.so.conf.d"}
	credentials = []string{"/etc/passwd", "/etc/shadow", "/etc/group", "/etc/gshadow", "/etc/sudoers", "/etc/sudoers.d", "/etc/ssh", "/etc/pam.d"}
	codeExts    = []string{".js", ".mjs", ".cjs", ".ts", ".py", ".pyc", ".rb", ".php", ".phtml", ".phar", ".pl", ".lua", ".sh", ".bash", ".jar", ".war", ".class", ".so", ".node", ".wasm"}
	jobDirs     = []string{"/etc/crontab", "/etc/cron.d", "/etc/cron.hourly", "/etc/cron.daily", "/etc/cron.weekly", "/etc/cron.monthly", "/etc/crontabs", "/var/spool/cron"}
)

type item struct {
	Entry
	noise   bool
	mounted bool
}

// Analyze classifies changes. Path rules cover every change, stat calls find
// what only metadata shows: executables, symlinks and replaced files.
func Analyze(ctx context.Context, changes []Change, layout Layout, stat StatFunc, lim Limits) Report {
	// ref: 0d0c70c06b2e
	items := build(changes, layout, lim.CodeRoots)
	rep := Report{Total: len(items), Entries: []Entry{}}
	if lim.MaxChanges > 0 && len(items) > lim.MaxChanges {
		items = capItems(items, lim.MaxChanges)
		rep.Truncated = true
		rep.Unchecked = rep.Total - len(items)
	}

	calls := 0
	for _, i := range statOrder(items) {
		it := &items[i]
		var st FileStat
		ok := false
		if calls < lim.MaxStats && ctx.Err() == nil {
			calls++
			var err error
			st, err = stat(ctx, it.Path)
			ok = err == nil
		}
		if !ok {
			if len(it.Reasons) == 0 {
				rep.Unchecked++
			}
			continue
		}
		classify(it, st)
	}

	for i := range items {
		items[i].Suspicious = len(items[i].Reasons) > 0
		if items[i].Suspicious {
			rep.Suspicious++
		}
		if items[i].Reasons == nil {
			items[i].Reasons = []Reason{}
		}
	}
	slices.SortFunc(items, func(a, b item) int {
		if a.Suspicious != b.Suspicious {
			if a.Suspicious {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	for _, it := range items {
		switch {
		case it.noise && !it.Suspicious:
			rep.Noise++
		case len(rep.Entries) < lim.MaxEntries:
			rep.Entries = append(rep.Entries, it.Entry)
		default:
			rep.Omitted++
		}
	}
	return rep
}

func classify(it *item, st FileStat) {
	switch {
	case st.Mode.IsDir():
		it.Reasons = nil
		return
	case st.Mode&fs.ModeSymlink != 0:
		if it.Kind == KindAdded && riskyTarget(it.Path, st.LinkTarget) {
			it.Reasons = append(it.Reasons, ReasonSymlink)
		}
	case st.Mode.IsRegular():
		if st.Mode.Perm()&0o111 != 0 {
			it.Reasons = append(it.Reasons, ReasonExecutable)
		}
		if st.Mode&(fs.ModeSetuid|fs.ModeSetgid) != 0 {
			it.Reasons = append(it.Reasons, ReasonSetuid)
		}
	}
	// A modified path existed in the image, so the app's own code is covered here.
	if it.Kind == KindModified && !it.noise && !addedBytecode(it.Path, it.Kind) && !slices.Contains(startupRewrites, it.Path) {
		it.Reasons = append(it.Reasons, ReasonModifiedFile)
	}
}

// startupRewrites are files stock images rewrite on every start; still listed, not flagged.
var startupRewrites = []string{"/etc/nginx/conf.d/default.conf"}

func riskyTarget(link, target string) bool {
	if target == "" {
		return false
	}
	if !path.IsAbs(target) {
		target = path.Join(path.Dir(link), target)
	}
	target = path.Clean(target)
	return under(target, noiseDirs) || under(target, binaryDirs) || under(target, libraryDirs)
}

// statOrder spreads the stat budget over directories in random order, so many
// decoy files cannot starve it. Paths already flagged by name go last.
func statOrder(items []item) []int {
	var flagged []int
	byDir := map[string][]int{}
	for i, it := range items {
		switch {
		case it.mounted || it.Kind == KindDeleted:
		case len(it.Reasons) > 0:
			flagged = append(flagged, i)
		default:
			dir := path.Dir(it.Path)
			byDir[dir] = append(byDir[dir], i)
		}
	}
	var app, noise [][]int
	for _, group := range byDir {
		shuffle(group)
		if items[group[0]].noise {
			noise = append(noise, group)
		} else {
			app = append(app, group)
		}
	}
	shuffle(app)
	shuffle(noise)
	// Alternate, so a flood of app directories cannot starve the temporary ones.
	groups := make([][]int, 0, len(app)+len(noise))
	for i := range max(len(app), len(noise)) {
		if i < len(app) {
			groups = append(groups, app[i])
		}
		if i < len(noise) {
			groups = append(groups, noise[i])
		}
	}
	var order []int
	for round := 0; len(groups) > 0; round++ {
		left := groups[:0]
		for _, g := range groups {
			order = append(order, g[round])
			if round+1 < len(g) {
				left = append(left, g)
			}
		}
		groups = left
	}
	shuffle(flagged)
	return append(order, flagged...)
}

func shuffle[T any](s []T) {
	rand.Shuffle(len(s), func(i, j int) { s[i], s[j] = s[j], s[i] }) //nolint:gosec,forbidigo // check order only; the v2 global source is OS seeded
}

// capItems keeps name-flagged paths, then a random sample of the rest.
func capItems(items []item, limit int) []item {
	shuffle(items)
	slices.SortStableFunc(items, func(a, b item) int { return min(len(b.Reasons), 1) - min(len(a.Reasons), 1) })
	return items[:limit]
}

// build drops the parent directory rows Docker adds for every changed file.
func build(changes []Change, layout Layout, fallback []string) []item {
	codeRoots := []string{layout.WorkingDir}
	noWorkdir := path.Clean(layout.WorkingDir) == "/" || path.Clean(layout.WorkingDir) == "."
	if noWorkdir {
		codeRoots = fallback
	}
	parents := map[string]bool{}
	for _, c := range changes {
		for dir := path.Dir(path.Clean(c.Path)); dir != "/" && dir != "." && !parents[dir]; dir = path.Dir(dir) {
			parents[dir] = true
		}
	}
	items := make([]item, 0, len(changes))
	for _, c := range changes {
		p := path.Clean(c.Path)
		if p == "/" || (parents[p] && c.Kind != KindDeleted) {
			continue
		}
		it := item{Entry: Entry{Path: p, Kind: c.Kind}, mounted: under(p, layout.Mounts)}
		it.noise = it.mounted || under(p, noiseDirs)
		if !it.noise {
			inCode := under(p, codeRoots) || (noWorkdir && path.Dir(p) == "/")
			it.Reasons = pathReasons(p, c.Kind, inCode)
		}
		items = append(items, it)
	}
	return items
}

// Interpreters add bytecode caches on first import; a changed one is not that.
func addedBytecode(p, kind string) bool {
	return kind == KindAdded && strings.Contains(p, "/__pycache__/") && strings.HasSuffix(p, ".pyc")
}

func pathReasons(p, kind string, inCode bool) []Reason {
	var out []Reason
	if under(p, binaryDirs) {
		out = append(out, ReasonSystemBinary)
	}
	if under(p, libraryDirs) && !addedBytecode(p, kind) {
		out = append(out, ReasonSystemLibrary)
	}
	if under(p, credentials) || strings.Contains(p, "/.ssh/") {
		out = append(out, ReasonCredential)
	}
	if under(p, jobDirs) {
		out = append(out, ReasonScheduledJob)
	}
	if kind == KindAdded && inCode && slices.Contains(codeExts, strings.ToLower(path.Ext(p))) && !addedBytecode(p, kind) {
		out = append(out, ReasonAddedCode)
	}
	return out
}

func under(p string, roots []string) bool {
	for _, r := range roots {
		r = path.Clean(r)
		if r == "/" || r == "." {
			continue
		}
		if p == r || strings.HasPrefix(p, r+"/") {
			return true
		}
	}
	return false
}
