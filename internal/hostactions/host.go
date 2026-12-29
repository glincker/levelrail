// Package hostactions runs the few root level changes Levelrail makes to its own server: power, SSH and Docker settings.
package hostactions

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Fixed binaries. Nothing outside this list is ever run.
const (
	binShutdown    = "/sbin/shutdown"
	binSystemctl   = "/usr/bin/systemctl"
	binSystemdRun  = "/usr/bin/systemd-run"
	binSSHD        = "/usr/sbin/sshd"
	binDockerd     = "/usr/bin/dockerd"
	binJournalctl  = "/usr/bin/journalctl"
	binShell       = "/bin/sh"
	binTimedatectl = "/usr/bin/timedatectl"

	maxFile    = 256 << 10
	cmdTimeout = 2 * time.Minute
)

// ErrRefused marks a change refused because it is unsafe or unproven on this host.
var ErrRefused = errors.New("refused")

func refuse(format string, args ...any) error {
	// ref: bebfafd2a252
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, args...))
}

// Host is the server being changed. Tests replace it.
type Host interface {
	Run(ctx context.Context, bin string, args ...string) (string, error)
	Read(path string) ([]byte, error)
	Write(path string, data []byte, perm fs.FileMode) error
	// WriteLike replaces path with a file that has the mode and owner of like, or 0644 when like is missing.
	WriteLike(path string, data []byte, like string) error
	Rename(from, to string) error
	Remove(path string) error
	// KeyFileTrusted says whether sshd accepts the owner and mode of an authorized_keys file.
	KeyFileTrusted(path string, uid int) bool
	// Unavailable says why nothing may be changed here, or "" when it may.
	Unavailable() string
	// DockerInfo asks the running daemon for its swarm node state and whether live-restore is on.
	DockerInfo(ctx context.Context) (swarmState string, liveRestore bool, err error)
}

// System is the real host.
type System struct{}

// Run implements Host.
func (System) Run(ctx context.Context, bin string, args ...string) (string, error) {
	switch bin {
	case binShutdown, binSystemctl, binSystemdRun, binSSHD, binDockerd, binJournalctl:
	default:
		return "", fmt.Errorf("run %s: not an allowed binary", bin)
	}
	ctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // fixed binary set, fixed or validated arguments
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s: %w: %s", bin, err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// TimeSync runs timedatectl or systemctl for the time sync check and returns stdout.
func TimeSync(ctx context.Context, limit time.Duration, argv ...string) ([]byte, error) {
	bins := map[string]string{"timedatectl": binTimedatectl, "systemctl": binSystemctl}
	if len(argv) == 0 || bins[argv[0]] == "" {
		return nil, refuse("not a time sync command")
	}
	return output(ctx, limit, append([]string{bins[argv[0]]}, argv[1:]...)...)
}

// output returns stdout, and puts stderr in the error so the operator sees why it failed.
func output(ctx context.Context, limit time.Duration, argv ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).Output() //nolint:gosec // callers pass a fixed binary and fixed arguments
	var exit *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return out, fmt.Errorf("%s did not finish within %s: %w", argv[0], limit, ctx.Err())
	case errors.As(err, &exit) && len(exit.Stderr) > 0:
		return out, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
	}
	return out, err
}

// Read implements Host with a size cap.
func (System) Read(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // callers pass fixed system paths or home directories from passwd
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err == nil && len(data) > maxFile {
		return nil, fmt.Errorf("%s is too large", path)
	}
	return data, err
}

// Write implements Host. It syncs, so the undo files are on disk before the change they undo.
func (System) Write(path string, data []byte, perm fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm) //nolint:gosec // fixed system paths
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// WriteLike implements Host. A leftover at path is removed first, since its mode may be too open.
func (System) WriteLike(path string, data []byte, like string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	info, err := os.Stat(like)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // fixed system paths
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		if info == nil {
			err = f.Chmod(0o644)
		} else if err = keepOwner(f, info); err == nil {
			err = f.Chmod(info.Mode().Perm())
		}
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// Rename implements Host.
func (System) Rename(from, to string) error { return os.Rename(from, to) }

// Remove implements Host.
func (System) Remove(path string) error {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Unavailable implements Host.
func (System) Unavailable() string {
	if runtime.GOOS != "linux" {
		return "only a Linux server can be changed"
	}
	if os.Geteuid() != 0 {
		return "the control plane does not run as root on this server"
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return "the control plane runs in a container and cannot change the server under it"
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return "this server does not run systemd"
	}
	return ""
}

// checkPlanHash refuses a change that is not the one the operator reviewed.
func checkPlanHash(shown, now string) error {
	switch shown {
	case now:
		return nil
	case "":
		return refuse("plan_hash is required: preview the change first and send the hash it returns")
	default:
		return refuse("the server changed since the preview, nothing was changed; preview again")
	}
}

func available(h Host) error {
	if h == nil {
		return refuse("server changes are not set up on this install")
	}
	if reason := h.Unavailable(); reason != "" {
		return refuse("%s", reason)
	}
	return nil
}

func exists(h Host, path string) (bool, error) {
	_, err := h.Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
