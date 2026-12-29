// Package hardening suggests a read-only root layout from what a running
// container has been seen to write. It applies nothing.
package hardening

import (
	"path"
	"slices"
	"strings"
	"time"
)

// Reasons a suggestion is withheld.
const (
	ReasonTooYoung   = "too_young"
	ReasonAgeUnknown = "age_unknown"
)

// Input is what was observed, merged over an app's running containers.
type Input struct {
	// Paths are the changed paths. A directory that only contains others is ignored.
	Paths []string
	// Mounts are targets already covered by a volume or tmpfs.
	Mounts      []string
	WorkingDirs []string
	// Age is that of the youngest container, zero when unknown.
	Age        time.Duration
	MinAge     time.Duration
	MaxEntries int
}

// Suggestion lists the directories that need to stay writable with a read-only root.
type Suggestion struct {
	Available     bool   `json:"available"`
	Reason        string `json:"reason,omitempty"`
	AgeSeconds    int64  `json:"age_seconds"`
	MinAgeSeconds int64  `json:"min_age_seconds"`
	// Tmpfs holds scratch paths, safe to lose on restart.
	Tmpfs []string `json:"tmpfs"`
	// Volumes holds paths whose content should survive a restart.
	Volumes []string `json:"volumes"`
	// Blocked holds written directories that a mount would break, since it hides image files.
	Blocked   []string `json:"blocked"`
	Truncated bool     `json:"truncated"`
}

var (
	kernelDirs  = []string{"/proc", "/sys", "/dev"}
	scratchDirs = []string{"/tmp", "/var/tmp", "/run", "/var/cache", "/var/log"}
	imageDirs   = []string{"/bin", "/sbin", "/lib", "/lib32", "/lib64", "/usr", "/etc"}
)

// Suggest turns observed writes into a suggestion, or says why it cannot yet.
func Suggest(in Input) Suggestion {
	// ref: 972ff7d2ab20
	out := Suggestion{
		AgeSeconds: int64(in.Age / time.Second), MinAgeSeconds: int64(in.MinAge / time.Second),
		Tmpfs: []string{}, Volumes: []string{}, Blocked: []string{},
	}
	switch {
	case in.Age <= 0:
		out.Reason = ReasonAgeUnknown
		return out
	case in.Age < in.MinAge:
		out.Reason = ReasonTooYoung
		return out
	}
	out.Available = true

	paths := make([]string, 0, len(in.Paths))
	parents := map[string]bool{}
	for _, p := range in.Paths {
		p = clean(p)
		paths = append(paths, p)
		for d := path.Dir(p); d != "/" && d != "."; d = path.Dir(d) {
			parents[d] = true
		}
	}
	mounts := make([]string, 0, len(in.Mounts))
	for _, m := range in.Mounts {
		m = clean(m)
		mounts = append(mounts, m)
		// Docker reports the parents of a mount point as changed.
		for d := path.Dir(m); d != "/" && d != "."; d = path.Dir(d) {
			parents[d] = true
		}
	}
	for _, p := range paths {
		if parents[p] || underAny(p, mounts) || underAny(p, kernelDirs) {
			continue
		}
		if i := slices.IndexFunc(scratchDirs, func(d string) bool { return under(p, d) }); i >= 0 {
			if p != scratchDirs[i] {
				out.Tmpfs = append(out.Tmpfs, scratchDirs[i])
			}
			continue
		}
		dir := path.Dir(p)
		if dir == "/" || underAny(dir, imageDirs) || slices.ContainsFunc(in.WorkingDirs, func(w string) bool { return clean(w) == dir }) {
			out.Blocked = append(out.Blocked, dir)
			continue
		}
		out.Volumes = append(out.Volumes, dir)
	}
	out.Tmpfs = out.cap(compact(out.Tmpfs), in.MaxEntries)
	out.Volumes = out.cap(shallowest(out.Volumes), in.MaxEntries)
	out.Blocked = out.cap(compact(out.Blocked), in.MaxEntries)
	return out
}

func (s *Suggestion) cap(list []string, limit int) []string {
	if limit > 0 && len(list) > limit {
		s.Truncated = true
		return list[:limit]
	}
	return list
}

// clean also folds the /var/run symlink into /run.
func clean(p string) string {
	p = path.Clean("/" + p)
	if under(p, "/var/run") {
		return strings.TrimPrefix(p, "/var")
	}
	return p
}

func under(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

func underAny(p string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(d string) bool { return under(p, d) })
}

func compact(list []string) []string {
	slices.Sort(list)
	return slices.Compact(list)
}

// shallowest drops directories already covered by another one in the list.
func shallowest(list []string) []string {
	list = compact(list)
	out := []string{}
	for _, d := range list {
		if !underAny(d, out) {
			out = append(out, d)
		}
	}
	return out
}
