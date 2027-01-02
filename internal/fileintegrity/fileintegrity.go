// Package fileintegrity records hashes of a short list of system paths and reports what changed later.
// It stores no file contents and runs only when called.
package fileintegrity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// EnvPaths overrides the watched paths with a comma separated list.
const EnvPaths = "APP_FILE_CHECK_PATHS"

const (
	maxEntries   = 5000
	maxHashBytes = 16 << 20
)

// ErrTooManyFiles is returned when the watched paths hold more files than a short list should.
var ErrTooManyFiles = errors.New("fileintegrity: too many files under the watched paths")

// DefaultPaths are the files that grant access or run things on a server.
func DefaultPaths() []string {
	// ref: df829900d23b
	return []string{
		"/etc/passwd", "/etc/group", "/etc/shadow", "/etc/sudoers", "/etc/sudoers.d",
		"/etc/ssh/sshd_config", "/etc/ssh/sshd_config.d", "/root/.ssh/authorized_keys",
		"/etc/crontab", "/etc/cron.d", "/etc/systemd/system", "/etc/docker/daemon.json",
		"/etc/ld.so.preload",
	}
}

// Paths returns the list from EnvPaths, or DefaultPaths when it is unset.
func Paths(lookupEnv func(string) (string, bool)) []string {
	v, _ := lookupEnv(EnvPaths)
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, filepath.Clean(p))
		}
	}
	if len(out) == 0 {
		return DefaultPaths()
	}
	return out
}

// Entry is the recorded state of one file. Problem is set when it could not be read.
type Entry struct {
	Type    string `json:"type"`
	Mode    string `json:"mode,omitempty"`
	Size    int64  `json:"size,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	Target  string `json:"target,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// Snapshot is the state of every file under Roots.
type Snapshot struct {
	Roots   []string         `json:"roots"`
	TakenAt time.Time        `json:"taken_at"`
	Files   map[string]Entry `json:"files"`
}

// Scan reads the roots without following symlinks. A missing root records nothing.
func Scan(ctx context.Context, roots []string, now time.Time) (Snapshot, error) {
	snap := Snapshot{Roots: roots, TakenAt: now.UTC(), Files: map[string]Entry{}}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					snap.Files[p] = Entry{Type: "unreadable", Problem: problem(err)}
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if len(snap.Files) >= maxEntries {
				return fmt.Errorf("%w: over %d", ErrTooManyFiles, maxEntries)
			}
			snap.Files[p] = describe(p)
			return nil
		})
		if err != nil {
			return Snapshot{}, fmt.Errorf("fileintegrity: scan %s: %w", root, err)
		}
	}
	return snap, nil
}

func problem(err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return "permission denied"
	}
	return "read failed"
}

func describe(p string) Entry {
	info, err := os.Lstat(p)
	if err != nil {
		return Entry{Type: "unreadable", Problem: problem(err)}
	}
	e := Entry{Type: "file", Mode: info.Mode().String(), Size: info.Size()}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		e.Type, e.Size = "symlink", 0
		if e.Target, err = os.Readlink(p); err != nil {
			e.Problem = problem(err)
		}
	case !info.Mode().IsRegular():
		e.Type = "special"
	case info.Size() <= maxHashBytes:
		if e.SHA256, err = hashFile(p); err != nil {
			e.Problem = problem(err)
		}
	default:
		e.Problem = "too large to hash"
	}
	return e
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p) //nolint:gosec // operator configured path
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, maxHashBytes)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Change is one difference. What lists the fields that differ.
type Change struct {
	Path string   `json:"path"`
	What []string `json:"what,omitempty"`
}

// Report is the difference between a baseline and a later scan.
type Report struct {
	BaselineAt time.Time `json:"baseline_at"`
	Added      []Change  `json:"added"`
	Removed    []Change  `json:"removed"`
	Changed    []Change  `json:"changed"`
	Unchanged  int       `json:"unchanged"`
	Unreadable []string  `json:"unreadable"`
}

// Clean reports whether nothing differs.
func (r Report) Clean() bool { return len(r.Added)+len(r.Removed)+len(r.Changed) == 0 }

// Compare lists what differs between base and now, sorted by path.
func Compare(base, now Snapshot) Report {
	r := Report{BaselineAt: base.TakenAt, Added: []Change{}, Removed: []Change{}, Changed: []Change{}, Unreadable: []string{}}
	for p, cur := range now.Files {
		if cur.Problem != "" {
			r.Unreadable = append(r.Unreadable, p)
		}
		old, ok := base.Files[p]
		if !ok {
			r.Added = append(r.Added, Change{Path: p})
			continue
		}
		if what := differences(old, cur); len(what) > 0 {
			r.Changed = append(r.Changed, Change{Path: p, What: what})
		} else {
			r.Unchanged++
		}
	}
	for p := range base.Files {
		if _, ok := now.Files[p]; !ok {
			r.Removed = append(r.Removed, Change{Path: p})
		}
	}
	for _, list := range [][]Change{r.Added, r.Removed, r.Changed} {
		sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
	}
	sort.Strings(r.Unreadable)
	return r
}

func differences(a, b Entry) []string {
	var out []string
	add := func(diff bool, name string) {
		if diff {
			out = append(out, name)
		}
	}
	add(a.Type != b.Type, "type")
	add(a.Mode != b.Mode, "permissions")
	add(a.SHA256 != b.SHA256 || a.Size != b.Size, "content")
	add(a.Target != b.Target, "link target")
	add(a.Problem != b.Problem, "readability")
	return out
}

// Save writes the snapshot, owner only, replacing any earlier one atomically.
func Save(path string, s Snapshot) error {
	body, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("fileintegrity: encode baseline: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("fileintegrity: create baseline directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".file-check-*")
	if err != nil {
		return fmt.Errorf("fileintegrity: write baseline: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.Write(body)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return fmt.Errorf("fileintegrity: write baseline: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("fileintegrity: write baseline: %w", err)
	}
	return nil
}

// Load reads a saved baseline.
func Load(path string) (Snapshot, error) {
	body, err := os.ReadFile(path) //nolint:gosec // operator configured path
	if err != nil {
		return Snapshot{}, fmt.Errorf("fileintegrity: read baseline: %w", err)
	}
	var s Snapshot
	if err := json.Unmarshal(body, &s); err != nil {
		return Snapshot{}, fmt.Errorf("fileintegrity: decode baseline: %w", err)
	}
	return s, nil
}
