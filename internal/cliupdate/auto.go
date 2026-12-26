package cliupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/kit/semver"
)

// Auto update modes. An unset setting behaves as off.
const (
	AutoOff = "off"
	AutoAsk = "ask"
	AutoOn  = "on"
)

const autoStateFile = "auto-update.json"

// ErrSwapBusy means another process is replacing the same executable.
var ErrSwapBusy = errors.New("another update or rollback of this executable is already running")

type autoState struct {
	CheckedAt time.Time `json:"checked_at"`
	// Held versions were rolled back and are never installed automatically again.
	Held          []string `json:"held,omitempty"`
	Installed     string   `json:"installed,omitempty"`
	InstalledPath string   `json:"installed_path,omitempty"`
}

// Auto updates a plain binary install on the user's behalf, through Update.
type Auto struct {
	Source  Source
	Current string
	ExePath string
	// Dir is the CLI's config directory, where throttle and hold state live.
	Dir string
	// Interval spaces release checks; 0 or less disables them.
	Interval    time.Duration
	TUFCacheDir string
	Verify      func(ctx context.Context, checksumsPath, bundlePath string) (string, error)
	Now         func() time.Time
}

// AutoEligible reports whether this install may ever be replaced without being asked by name.
func AutoEligible(method, exePath, current, goos string) bool {
	// ref: 26486f16cb3b
	if method != MethodBinary || goos == "windows" || exePath == "" || ManagedPathHint(exePath) != "" {
		return false
	}
	_, ok := semver.Compare(current, current)
	return ok && current != "dev"
}

// Plan returns the release to install, or "" when there is nothing to do yet.
func (a Auto) Plan(ctx context.Context) string {
	if a.Dir == "" || a.Interval <= 0 || a.Current == "dev" {
		return ""
	}
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	path := filepath.Join(a.Dir, autoStateFile)
	st := readAutoState(path)
	// Running older than what we installed here means it was rolled back, however that was done.
	if st.InstalledPath == a.ExePath && Newer(a.Current, st.Installed) {
		st.hold(st.Installed)
		st.Installed, st.InstalledPath = "", ""
		writeAutoState(path, st)
	}
	t := now()
	if !st.CheckedAt.IsZero() && t.Sub(st.CheckedAt) < a.Interval {
		return ""
	}
	// Saved before the fetch, so an offline machine costs one attempt per interval.
	st.CheckedAt = t
	if !writeAutoState(path, st) {
		return ""
	}
	latest, err := a.Source.Latest(ctx)
	if err != nil || !Newer(a.Current, latest) || slices.Contains(st.Held, latest) {
		return ""
	}
	return latest
}

// Apply installs target with the same checksum and signature checks as a manual update.
func (a Auto) Apply(ctx context.Context, target string) (Result, error) {
	res := Result{Action: ActionUpToDate, Current: a.Current, Target: a.Current, Path: a.ExePath}
	if !Newer(a.Current, target) || slices.Contains(readAutoState(filepath.Join(a.Dir, autoStateFile)).Held, target) {
		return res, nil
	}
	unlock, err := LockSwap(a.ExePath)
	if err != nil {
		return res, err
	}
	defer unlock()
	// Another process may have swapped the file since we started; a second swap would lose the backup.
	onDisk, err := InstalledVersion(ctx, a.ExePath)
	if err != nil {
		return res, fmt.Errorf("read the installed version: %w", err)
	}
	if onDisk != a.Current {
		return res, nil
	}
	res, err = Update(ctx, Options{
		Source: a.Source, Current: a.Current, Target: target, ExePath: a.ExePath,
		TUFCacheDir: a.TUFCacheDir, Verify: a.Verify,
	})
	if err != nil {
		return res, err
	}
	path := filepath.Join(a.Dir, autoStateFile)
	st := readAutoState(path)
	st.Installed, st.InstalledPath = target, a.ExePath
	writeAutoState(path, st)
	return res, nil
}

// HoldVersion stops automatic updates from installing version again, for example after a rollback.
func HoldVersion(dir, version string) {
	if dir == "" || version == "" || version == "dev" {
		return
	}
	path := filepath.Join(dir, autoStateFile)
	st := readAutoState(path)
	st.hold(version)
	writeAutoState(path, st)
}

// LockSwap takes a non-blocking lock on the executable's directory, so two processes never swap at once.
func LockSwap(exePath string) (func(), error) {
	noop := func() {}
	if runtime.GOOS == "windows" {
		return noop, nil
	}
	d, err := os.Open(filepath.Dir(exePath)) //nolint:gosec // directory of the running executable
	if err != nil {
		// An unreadable directory cannot be swapped either; the update itself reports why.
		return noop, nil
	}
	if !vmruntime.TryLockFile(d) {
		_ = d.Close()
		return nil, ErrSwapBusy
	}
	return func() { _ = d.Close() }, nil
}

func (s *autoState) hold(v string) {
	if !slices.Contains(s.Held, v) {
		s.Held = append(s.Held, v)
	}
}

func readAutoState(path string) autoState {
	var st autoState
	data, err := os.ReadFile(path) //nolint:gosec // path is under the CLI's own config directory
	if err != nil || json.Unmarshal(data, &st) != nil {
		return autoState{}
	}
	return st
}

func writeAutoState(path string, st autoState) bool {
	data, err := json.Marshal(st)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return false
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return false
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	if cerr := f.Close(); werr != nil || cerr != nil || os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
		return false
	}
	return true
}
