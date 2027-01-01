// Package hostsysctl raises a few named kernel settings and persists each in its own sysctl.d file.
// It runs no host command and only ever raises a value.
package hostsysctl

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/hostdiag"
)

// marker is the first line of every file this package writes; a file without it is never touched.
const marker = "# Written by Levelrail. Delete this file to undo.\n"

// OvercommitMemory is the setting Redis warns about when it is 0.
const OvercommitMemory = "vm.overcommit_memory"

var allowed = map[string]bool{
	OvercommitMemory:              true,
	hostdiag.CheckMaxMapCount:     true,
	hostdiag.CheckInotifyWatches:  true,
	hostdiag.CheckInotifyInstance: true,
}

// Target is the floor one setting should reach.
type Target struct {
	Name  string
	Floor int64
}

// Change raises one setting and names the file that keeps it.
type Change struct {
	Name     string
	Old, New int64
	File     string
}

// Undo is what a person runs on the host to go back.
func (c Change) Undo() string {
	// ref: ec60a07b8f24
	return fmt.Sprintf("sudo rm %s && sudo sysctl -w %s=%d", c.File, c.Name, c.Old)
}

// Host is the file seam: the live /proc/sys tree and the sysctl.d directory.
type Host struct {
	ProcSys string
	Dir     string
}

// System is the real host.
func System() Host { return Host{ProcSys: "/proc/sys", Dir: "/etc/sysctl.d"} }

// applyMu keeps two applies from restoring each other's old value.
var applyMu sync.Mutex

func (h Host) livePath(name string) string {
	return filepath.Join(h.ProcSys, filepath.FromSlash(strings.ReplaceAll(name, ".", "/")))
}

// "99-z" sorts after 99-sysctl.conf, so a lower value there cannot win at boot.
func (h Host) filePath(name string) string {
	return filepath.Join(h.Dir, "99-zz-levelrail-"+name+".conf")
}

func (h Host) read(name string) (int64, error) {
	b, err := os.ReadFile(h.livePath(name)) // #nosec G304 -- name is an allowed setting
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
}

func (h Host) write(name string, v int64) error {
	// #nosec G304 G306 -- name is an allowed setting
	return os.WriteFile(h.livePath(name), []byte(strconv.FormatInt(v, 10)+"\n"), 0o644)
}

// owned refuses a file, or a link, that this package did not write.
func owned(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check %s: %w", path, err)
	}
	if info.Mode().IsRegular() {
		b, err := os.ReadFile(path) // #nosec G304 -- fixed directory and allowed setting name
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if bytes.HasPrefix(b, []byte(marker)) {
			return nil
		}
	}
	return fmt.Errorf("%s exists and was not written by Levelrail, so change it by hand", path)
}

// Plan lists the settings below their floor. Unreadable values are left out. The changes are
// returned with the error when a file is in the way, so they can still be shown.
func (h Host) Plan(targets []Target) ([]Change, error) {
	var out []Change
	var errs []error
	for _, t := range targets {
		if !allowed[t.Name] {
			return nil, fmt.Errorf("%s is not a setting that can be raised", t.Name)
		}
		cur, err := h.read(t.Name)
		if err != nil || cur >= t.Floor {
			continue
		}
		c := Change{Name: t.Name, Old: cur, New: t.Floor, File: h.filePath(t.Name)}
		out = append(out, c)
		errs = append(errs, owned(c.File))
	}
	return out, errors.Join(errs...)
}

// Apply raises each setting and writes its file. A failed file write puts the old value back.
func (h Host) Apply(changes []Change) error {
	applyMu.Lock()
	defer applyMu.Unlock()
	for _, c := range changes {
		if err := h.apply(c); err != nil {
			return err
		}
	}
	return nil
}

func (h Host) apply(c Change) error {
	if !allowed[c.Name] {
		return fmt.Errorf("%s is not a setting that can be raised", c.Name)
	}
	// Read again: someone may have raised it since the plan.
	old, err := h.read(c.Name)
	if err != nil {
		return fmt.Errorf("read %s: %w", c.Name, err)
	}
	if old >= c.New {
		return nil
	}
	path := h.filePath(c.Name)
	if err := owned(path); err != nil {
		return err
	}
	if err := h.write(c.Name, c.New); err != nil {
		return fmt.Errorf("set %s: %w", c.Name, err)
	}
	if err := persist(path, fmt.Sprintf("%s%s=%d\n", marker, c.Name, c.New)); err != nil {
		if rerr := h.write(c.Name, old); rerr != nil {
			err = errors.Join(err, fmt.Errorf("put %s back to %d: %w", c.Name, old, rerr))
		}
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// persist replaces the file by rename so a crash never leaves a torn one.
func persist(path, content string) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".levelrail-*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()
	if _, err = f.WriteString(content); err != nil {
		return err
	}
	if err = f.Chmod(0o644); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
