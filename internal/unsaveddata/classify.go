// Package unsaveddata finds the files an app wrote inside its container, which the next
// new container does not have, and copies a folder of them with a content check.
package unsaveddata

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"time"
)

// Kinds of change the container diff reports.
const (
	KindAdded    = "added"
	KindModified = "modified"
)

// Reasons a folder is reported, most telling first.
const (
	ReasonSQLite      = "sqlite"
	ReasonUploads     = "uploads"
	ReasonImageVolume = "image_volume"
	ReasonFiles       = "files"
)

// Reasons a volume cannot go over a folder.
const (
	BlockedRoot     = "root"
	BlockedWorkdir  = "working_dir"
	BlockedCode     = "code_folder"
	BlockedSystem   = "system_folder"
	BlockedSymlink  = "symlink"
	BlockedHasMount = "contains_mount"
	BlockedMounted  = "already_mounted"
)

// Change is one path of the container's writable layer.
type Change struct {
	Path string
	Kind string
}

// Stat is one path's metadata.
type Stat struct {
	Mode       fs.FileMode
	Size       int64
	ModTime    time.Time
	LinkTarget string
}

// Mount is one mounted path. Anonymous is a volume only the image asked for: a new container gets an empty one.
type Mount struct {
	Path      string
	Anonymous bool
}

// File is one regular file seen while reading an anonymous volume.
type File struct {
	Path    string
	Size    int64
	ModTime time.Time
}

// VolumeListing is what was read of one anonymous volume. Complete is false when the read stopped at its cap.
type VolumeListing struct {
	Files    []File
	Complete bool
	// Special counts devices and pipes, which a copy cannot carry.
	Special int
}

// Container is the metadata one check starts from.
type Container struct {
	// Image is the reference the container runs, empty when unknown.
	Image            string
	Changes          []Change
	Mounts           []Mount
	WorkingDir       string
	Created, Started time.Time
}

// Reader reads single paths of the container. File contents are never read for a check.
type Reader interface {
	Stat(ctx context.Context, path string) (Stat, error)
	ListVolume(ctx context.Context, path string) (VolumeListing, error)
}

// Limits bounds one check.
type Limits struct {
	MaxChanges, MaxStats int
	// CodeRoots are used when the image sets no working directory.
	CodeRoots []string
	// Ignored paths are never reported, on top of the built-in temporary, cache and log folders.
	Ignored []string
	// StartGrace is how long after a start a write still counts as part of starting up.
	StartGrace time.Duration
}

// Folder is one folder with files the next new container does not have.
type Folder struct {
	Path   string
	Reason string
	Files  int
	Bytes  int64
	// AtLeast is set when some files could not be measured.
	AtLeast   bool
	LastWrite time.Time
	// Blocked says why no volume can go here. Empty means it can.
	Blocked string
}

// Report is the result of one check.
type Report struct {
	Folders []Folder
	Blocked []Folder
	// Other counts changed files that look like start-up output, code or system files.
	Other int
	// OtherIn counts them by the folder each one is in.
	OtherIn map[string]int
	// Aside counts those of Other that are no cache, log or temporary file, so they may still matter.
	Aside int
	// AsideIn names the folders most of them are in.
	AsideIn []string
	// Unchecked counts files that could not be looked at. Above zero, an empty report is no all clear.
	Unchecked int
	Truncated bool
}

// OtherOutside counts the files of Other that are in none of folders. A folder is copied whole, with those in it.
func (r Report) OtherOutside(folders []string) int {
	n := 0
	for dir, files := range r.OtherIn {
		if !underAny(dir, folders) {
			n += files
		}
	}
	return n
}

// Incomplete reports whether part of the container was not looked at.
func (r Report) Incomplete() bool { return r.Unchecked > 0 || r.Truncated }

var (
	noiseRoots  = []string{"/tmp", "/var/tmp", "/run", "/var/run", "/var/log", "/var/cache", "/var/spool", "/proc", "/sys", "/dev"}
	noiseNames  = nameSet("tmp", "temp", "log", "logs", "cache", "caches", ".cache", "node_modules", "__pycache__", ".npm", ".yarn", ".pnpm-store", ".git", "sessions")
	noiseSuffix = []string{".log", ".pid", ".sock", ".lock", ".tmp", ".swp", ".pyc"}
	systemRoots = []string{"/bin", "/boot", "/etc", "/lib", "/lib32", "/lib64", "/sbin", "/usr"}
	// systemTops hold many programs' files, so one volume must never cover them.
	systemTops  = nameSet("/", "/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib64", "/mnt", "/media", "/opt", "/proc", "/root", "/run", "/sbin", "/srv", "/sys", "/tmp", "/usr", "/usr/local", "/usr/share", "/usr/src", "/var", "/var/lib", "/var/local", "/var/opt")
	dataNames   = nameSet("data", "db", "database", "databases", "sqlite", "upload", "uploads", "media", "files", "storage", "attachments", "content", "images", "documents", "avatars", "backups", "persist", "persistent", "state", "userdata")
	uploadNames = nameSet("upload", "uploads", "media", "attachments", "images", "documents", "avatars")
	codeSuffix  = []string{".js", ".mjs", ".cjs", ".ts", ".py", ".rb", ".php", ".pl", ".sh", ".so", ".jar", ".class", ".go", ".map", ".css"}
)

func nameSet(names ...string) map[string]bool {
	// ref: 8bb732531f79
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

func hasSuffix(p string, suffixes []string) bool {
	p = strings.ToLower(p)
	return slices.ContainsFunc(suffixes, func(s string) bool { return strings.HasSuffix(p, s) })
}

func isSQLite(p string) bool {
	base := strings.ToLower(path.Base(p))
	for _, side := range []string{"-wal", "-shm", "-journal"} {
		base = strings.TrimSuffix(base, side)
	}
	return hasSuffix(base, []string{".db", ".db3", ".sqlite", ".sqlite3"})
}

// Under reports whether p is dir or inside it.
func Under(p, dir string) bool {
	return p == dir || dir == "/" || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

func underAny(p string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(d string) bool { return Under(p, d) })
}

type checker struct {
	c    Container
	lim  Limits
	code []string
	// workdir is set when code holds the image's own working directory.
	workdir bool
	added   map[string]bool
	aside   map[string]int
	report  Report
}

func newChecker(c Container, lim Limits) *checker {
	k := &checker{c: c, lim: lim, added: map[string]bool{}, aside: map[string]int{}}
	if wd := path.Clean("/" + c.WorkingDir); wd != "/" {
		k.code, k.workdir = []string{wd}, true
	} else {
		k.code = lim.CodeRoots
	}
	return k
}

// Analyze groups what the app wrote into folders. Start-up output, caches, logs, temporary
// files, code and system files are left out and only counted.
func Analyze(ctx context.Context, c Container, r Reader, lim Limits) Report {
	k := newChecker(c, lim)
	changes := c.Changes
	if lim.MaxChanges > 0 && len(changes) > lim.MaxChanges {
		changes, k.report.Truncated = changes[:lim.MaxChanges], true
	}
	parents := map[string]bool{}
	for _, ch := range changes {
		parents[path.Dir(ch.Path)] = true
		if ch.Kind == KindAdded {
			k.added[ch.Path] = true
		}
	}
	groups := map[string]*group{}
	for _, ch := range changes {
		if (ch.Kind != KindAdded && ch.Kind != KindModified) || parents[ch.Path] || k.mounted(ch.Path) {
			continue
		}
		if k.imageStartupEdit(ctx, r, ch) {
			continue
		}
		if k.leftOut(ch.Path) {
			k.setAside(ch.Path)
			continue
		}
		dir, blocked := k.folderFor(ch.Path)
		key := dir + "\x00" + blocked
		g := groups[key]
		if g == nil {
			g = &group{Folder: Folder{Path: dir, Blocked: blocked}}
			groups[key] = g
		}
		g.leaves = append(g.leaves, ch.Path)
	}
	k.measure(ctx, r, groups)
	k.volumes(ctx, r, groups)
	k.finish(ctx, r, groups)
	k.nameAside()
	return k.report
}

// nginxDefaultConf is rewritten by the official image's entrypoint to add an IPv6 listener.
const nginxDefaultConf = "/etc/nginx/conf.d/default.conf"

var nginxRepos = nameSet("nginx", "library/nginx", "docker.io/library/nginx", "nginxinc/nginx-unprivileged", "docker.io/nginxinc/nginx-unprivileged")

func repoOf(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	return ref
}

// imageStartupEdit is true only for that one edit made while the container started; a later write still counts.
func (k *checker) imageStartupEdit(ctx context.Context, r Reader, ch Change) bool {
	if ch.Kind != KindModified || ch.Path != nginxDefaultConf || !nginxRepos[repoOf(k.c.Image)] {
		return false
	}
	st, err := r.Stat(ctx, ch.Path)
	return err == nil && k.startup(st.ModTime)
}

// maxAsideFolders bounds how many folders of left out files are named.
const maxAsideFolders = 3

func (k *checker) setAside(p string) {
	k.report.Other++
	if k.report.OtherIn == nil {
		k.report.OtherIn = map[string]int{}
	}
	k.report.OtherIn[path.Dir(p)]++
	if !k.noise(p) {
		k.report.Aside++
		k.aside[path.Dir(p)]++
	}
}

func (k *checker) nameAside() {
	dirs := make([]string, 0, len(k.aside))
	for d := range k.aside {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool {
		if k.aside[dirs[i]] != k.aside[dirs[j]] {
			return k.aside[dirs[i]] > k.aside[dirs[j]]
		}
		return dirs[i] < dirs[j]
	})
	k.report.AsideIn = dirs[:min(len(dirs), maxAsideFolders)]
}

type group struct {
	Folder
	leaves  []string
	unknown int
}

func (g *group) add(f File) {
	g.Files++
	g.Bytes += f.Size
	if f.ModTime.After(g.LastWrite) {
		g.LastWrite = f.ModTime
	}
	if isSQLite(f.Path) {
		g.Reason = ReasonSQLite
	}
}

func (k *checker) mounted(p string) bool {
	return slices.ContainsFunc(k.c.Mounts, func(m Mount) bool { return Under(p, m.Path) })
}

func (k *checker) underCode(p string) bool { return underAny(p, k.code) }

// noise is a path that is meant to be thrown away.
func (k *checker) noise(p string) bool {
	if underAny(p, noiseRoots) || underAny(p, k.lim.Ignored) || hasSuffix(p, noiseSuffix) {
		return true
	}
	parts := strings.Split(strings.ToLower(p), "/")
	return slices.ContainsFunc(parts, func(s string) bool { return noiseNames[s] })
}

func (k *checker) leftOut(p string) bool {
	if k.noise(p) {
		return true
	}
	if underAny(p, systemRoots) && !k.underCode(p) {
		return true
	}
	return k.underCode(p) && hasSuffix(p, codeSuffix)
}

// blockedDir says why a volume must not cover dir.
func (k *checker) blockedDir(dir string) string {
	if dir == "/" {
		return BlockedRoot
	}
	// A parent of the code would hide it as well.
	if slices.ContainsFunc(k.code, func(root string) bool { return Under(root, dir) }) {
		if k.workdir {
			return BlockedWorkdir
		}
		return BlockedCode
	}
	if systemTops[dir] || (underAny(dir, systemRoots) && !k.underCode(dir)) {
		return BlockedSystem
	}
	return ""
}

func (k *checker) dataLike(dir string) bool {
	for _, root := range k.code {
		if rel, ok := strings.CutPrefix(dir, root+"/"); ok {
			return slices.ContainsFunc(strings.Split(strings.ToLower(rel), "/"), func(s string) bool { return dataNames[s] })
		}
	}
	return false
}

// folderFor picks the folder that came with the image, or the highest new one when that is not allowed.
func (k *checker) folderFor(file string) (dir, blocked string) {
	dir = path.Dir(file)
	top := ""
	for dir != "/" && k.added[dir] {
		top, dir = dir, path.Dir(dir)
	}
	why := k.blockedDir(dir)
	if why == "" && k.underCode(dir) && !k.dataLike(dir) {
		why = BlockedCode
	}
	if why == "" {
		return dir, ""
	}
	if top != "" && k.blockedDir(top) == "" {
		return top, ""
	}
	return dir, why
}

// startup reports whether a file dates from the image or from the container starting. Images that
// copy their defaults into place keep the old dates, so an older file is not the user's.
func (k *checker) startup(mod time.Time) bool {
	if mod.Before(k.c.Created.Add(k.lim.StartGrace)) {
		return true
	}
	return !mod.Before(k.c.Started) && mod.Before(k.c.Started.Add(k.lim.StartGrace))
}

// measure stats files folder by folder in turns, so one large folder cannot use up the budget.
func (k *checker) measure(ctx context.Context, r Reader, groups map[string]*group) {
	order := make([]*group, 0, len(groups))
	for _, key := range sortedKeys(groups) {
		g := groups[key]
		// Databases first: they matter most and must never fall past the cap.
		sort.SliceStable(g.leaves, func(i, j int) bool { return isSQLite(g.leaves[i]) && !isSQLite(g.leaves[j]) })
		order = append(order, g)
	}
	for i, used := 0, 0; ; i++ {
		more := false
		for _, g := range order {
			if i >= len(g.leaves) {
				continue
			}
			more = true
			if used >= k.lim.MaxStats || ctx.Err() != nil {
				g.unknown++
				continue
			}
			used++
			st, err := r.Stat(ctx, g.leaves[i])
			switch {
			case err != nil:
				g.unknown++
			case !st.Mode.IsRegular():
			case k.startup(st.ModTime) && !isSQLite(g.leaves[i]):
				k.setAside(g.leaves[i])
			default:
				g.add(File{Path: g.leaves[i], Size: st.Size, ModTime: st.ModTime})
			}
		}
		if !more {
			return
		}
	}
}

// volumes looks into the volumes only the image declares. The diff does not show them.
func (k *checker) volumes(ctx context.Context, r Reader, groups map[string]*group) {
	for _, m := range k.c.Mounts {
		if !m.Anonymous || k.noise(m.Path) {
			continue
		}
		list, err := r.ListVolume(ctx, m.Path)
		if err != nil {
			k.report.Unchecked++
			continue
		}
		blocked := k.blockedDir(m.Path)
		found := false
		for _, f := range list.Files {
			if k.noise(f.Path) {
				continue
			}
			if k.startup(f.ModTime) && !isSQLite(f.Path) {
				// Older files came with the image.
				if !f.ModTime.Before(k.c.Created) {
					k.setAside(f.Path)
				}
				continue
			}
			dir, why := m.Path, blocked
			if blocked != "" {
				if sub := dataFolderBelow(m.Path, f.Path); sub != "" {
					dir, why = sub, ""
				}
			}
			key := dir + "\x00" + why
			g := groups[key]
			if g == nil {
				g = &group{Folder: Folder{Path: dir, Blocked: why, Reason: ReasonImageVolume}}
				groups[key] = g
			}
			g.add(f)
			g.AtLeast = g.AtLeast || !list.Complete
			found = true
		}
		if !list.Complete && !found {
			k.report.Unchecked++
		}
	}
}

// dataFolderBelow finds the first folder below mount on the way to file with a data-like name.
func dataFolderBelow(mount, file string) string {
	dir := mount
	rel := strings.TrimPrefix(path.Dir(file), mount)
	for _, part := range strings.Split(strings.Trim(rel, "/"), "/") {
		if part == "" {
			return ""
		}
		dir = path.Join(dir, part)
		if dataNames[strings.ToLower(part)] {
			return dir
		}
	}
	return ""
}

func (k *checker) finish(ctx context.Context, r Reader, groups map[string]*group) {
	var open []*group
	for _, key := range sortedKeys(groups) {
		g := groups[key]
		if g.Files == 0 {
			k.report.Unchecked += g.unknown
			continue
		}
		// Files past the cap sit beside files known to be the user's.
		g.Files += g.unknown
		g.AtLeast = g.AtLeast || g.unknown > 0
		if g.Reason == "" {
			g.Reason = ReasonFiles
			if slices.ContainsFunc(strings.Split(strings.ToLower(g.Path), "/"), func(s string) bool { return uploadNames[s] }) {
				g.Reason = ReasonUploads
			}
		}
		if g.Blocked == "" {
			g.Blocked = k.blockedByMount(g.Path)
		}
		if g.Blocked == "" {
			if st, err := r.Stat(ctx, g.Path); err != nil {
				g.AtLeast = true
			} else if st.LinkTarget != "" || st.Mode&fs.ModeSymlink != 0 {
				g.Blocked = BlockedSymlink
			}
		}
		if g.Blocked != "" {
			k.report.Blocked = append(k.report.Blocked, g.Folder)
			continue
		}
		open = append(open, g)
	}
	// Shortest path first, so a folder inside another one joins it.
	sort.SliceStable(open, func(i, j int) bool { return len(open[i].Path) < len(open[j].Path) })
	for _, g := range open {
		i := slices.IndexFunc(k.report.Folders, func(f Folder) bool { return Under(g.Path, f.Path) })
		if i < 0 {
			k.report.Folders = append(k.report.Folders, g.Folder)
			continue
		}
		k.report.Folders[i] = join(k.report.Folders[i], g.Folder)
	}
	sort.Slice(k.report.Folders, func(i, j int) bool { return k.report.Folders[i].Path < k.report.Folders[j].Path })
}

// blockedByMount refuses a folder that has a mount inside it, or that a named mount already covers.
func (k *checker) blockedByMount(dir string) string {
	for _, m := range k.c.Mounts {
		if m.Path != dir && Under(m.Path, dir) {
			return BlockedHasMount
		}
		if !m.Anonymous && Under(dir, m.Path) {
			return BlockedMounted
		}
	}
	return ""
}

func join(a, b Folder) Folder {
	a.Files += b.Files
	a.Bytes += b.Bytes
	a.AtLeast = a.AtLeast || b.AtLeast
	if b.LastWrite.After(a.LastWrite) {
		a.LastWrite = b.LastWrite
	}
	for _, reason := range []string{ReasonSQLite, ReasonUploads, ReasonImageVolume} {
		if a.Reason == reason || b.Reason == reason {
			a.Reason = reason
			break
		}
	}
	return a
}

func sortedKeys(groups map[string]*group) []string {
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// VolumeName suggests a volume name for a folder that is not in taken.
func VolumeName(folder string, taken map[string]bool) string {
	var b strings.Builder
	for _, r := range strings.ToLower(path.Base(folder)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9' && b.Len() > 0:
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	base := strings.Trim(b.String(), "-")
	if base == "" {
		base = "data"
	}
	name := base
	for i := 2; taken[name]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}
