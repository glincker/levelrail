// Package hostconfig captures a fixed list of server configuration files and restores single files.
package hostconfig

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// safeList is the only set of files that is ever read or written. Credential files are not on it.
var safeList = []string{
	"etc/fstab", "etc/hosts", "etc/hostname", "etc/crontab", "etc/cron.d/*", "var/spool/cron/crontabs/*",
	"etc/systemd/system/*.service", "etc/systemd/system/*.timer", "etc/ssh/sshd_config", "etc/ssh/sshd_config.d/*.conf",
	"etc/sysctl.conf", "etc/sysctl.d/*.conf", "etc/docker/daemon.json", "etc/apt/sources.list", "etc/apt/sources.list.d/*",
	"etc/netplan/*.yaml",
}

// File is one captured file; Path is relative to the server root.
type File struct {
	Path string `json:"path"`
	Mode uint32 `json:"mode"`
	// Owner is nil on hosts without unix ownership and in snapshots taken before it was kept.
	Owner   *Owner `json:"owner,omitempty"`
	Content string `json:"content"`
	// Redacted files had secret looking values removed, so they are never written back.
	Redacted bool `json:"redacted,omitempty"`
}

// Owner is a file's numeric unix user and group.
type Owner struct {
	UID int `json:"uid"`
	GID int `json:"gid"`
}

const redactedValue = "[redacted]"

var (
	secretAssign = regexp.MustCompile(`(?im)((?:password|passwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|psk)["']?\s*(?:[:=]|\s)\s*)([^\s,}]+)`)
	urlUserinfo  = regexp.MustCompile(`(://[^/\s:@]+:)[^/\s@]+@`)
	// Directives that only name a setting and carry no secret.
	harmless = regexp.MustCompile(`(?i)^\s*(?:PasswordAuthentication|PermitRootLogin|KbdInteractiveAuthentication|PermitEmptyPasswords)\b`)
)

func redact(content string) (string, bool) {
	// ref: 8cf08c28c998
	lines := strings.Split(content, "\n")
	changed := false
	for i, l := range lines {
		if harmless.MatchString(l) {
			continue
		}
		out := urlUserinfo.ReplaceAllString(secretAssign.ReplaceAllString(l, "${1}"+redactedValue), "${1}"+redactedValue+"@")
		if out != l {
			lines[i], changed = out, true
		}
	}
	return strings.Join(lines, "\n"), changed
}

// Listed reports whether rel is on the safe list.
func Listed(rel string) bool {
	if rel != path.Clean(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "..") {
		return false
	}
	return slices.ContainsFunc(safeList, func(p string) bool {
		ok, err := path.Match(p, rel)
		return err == nil && ok
	})
}

// read returns the file at rel, or ok=false when it is missing, a link, too large or holds a private key.
func read(root, rel string, maxBytes int64) (File, bool, error) {
	full := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(full)
	if errors.Is(err, fs.ErrNotExist) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, fmt.Errorf("hostconfig: stat %s: %w", rel, err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxBytes {
		return File{}, false, nil
	}
	f, err := os.Open(full) //nolint:gosec // rel comes from the fixed safe list and is not a link
	if err != nil {
		return File{}, false, fmt.Errorf("hostconfig: open %s: %w", rel, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return File{}, false, fmt.Errorf("hostconfig: read %s: %w", rel, err)
	}
	if strings.Contains(string(data), "PRIVATE KEY-----") {
		return File{}, false, nil
	}
	content, redacted := redact(string(data))
	return File{Path: rel, Mode: uint32(info.Mode().Perm()), Owner: fileOwner(info), Content: content, Redacted: redacted}, true, nil
}

// Collect reads every listed file under root, sorted by path.
func Collect(root string, maxBytes int64) ([]File, error) {
	var out []File
	for _, pattern := range safeList {
		matches, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		if err != nil {
			return nil, fmt.Errorf("hostconfig: list %s: %w", pattern, err)
		}
		for _, m := range matches {
			rel, err := filepath.Rel(root, m)
			if err != nil {
				return nil, fmt.Errorf("hostconfig: path: %w", err)
			}
			f, ok, err := read(root, filepath.ToSlash(rel), maxBytes)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, f)
			}
		}
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// write replaces one listed file atomically, refusing links in the file or its directory.
func write(root string, f File) error {
	if !Listed(f.Path) || f.Redacted {
		return errors.New("hostconfig: this file cannot be restored")
	}
	full := filepath.Join(root, filepath.FromSlash(f.Path))
	dir := filepath.Dir(full)
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("hostconfig: root: %w", err)
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("hostconfig: the folder of %s is missing: %w", f.Path, err)
	}
	if realDir != filepath.Join(realRoot, filepath.FromSlash(path.Dir(f.Path))) {
		return fmt.Errorf("hostconfig: the folder of %s is a link", f.Path)
	}
	owner := f.Owner
	if info, err := os.Lstat(full); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("hostconfig: %s is not a regular file", f.Path)
		}
		if owner == nil {
			owner = fileOwner(info)
		}
	}
	tmp, err := os.CreateTemp(dir, ".restore-*")
	if err != nil {
		return fmt.Errorf("hostconfig: write %s: %w", f.Path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.WriteString(f.Content)
	if owner != nil {
		// Before the mode: a change of owner clears mode bits.
		err = errors.Join(err, tmp.Chown(owner.UID, owner.GID))
	}
	err = errors.Join(err, tmp.Chmod(fs.FileMode(f.Mode).Perm()), tmp.Sync(), tmp.Close())
	if err != nil {
		return fmt.Errorf("hostconfig: write %s: %w", f.Path, err)
	}
	if err := os.Rename(tmp.Name(), full); err != nil {
		return fmt.Errorf("hostconfig: replace %s: %w", f.Path, err)
	}
	return nil
}
