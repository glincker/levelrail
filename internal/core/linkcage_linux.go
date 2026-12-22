//go:build linux

package core

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// linkCred resolves the dedicated account. Anything that shares an identity with the server is refused.
func linkCred(name string) (*syscall.Credential, error) {
	// ref: 6c8ec54c8db7
	if os.Geteuid() != 0 {
		return nil, fmt.Errorf("%w: the server must run as root to switch to another user", errLinkIsolation)
	}
	u, err := user.Lookup(name)
	if err != nil {
		return nil, fmt.Errorf("%w: system user %q does not exist, run the installer again to create it", errLinkIsolation, name)
	}
	uid, uerr := strconv.ParseUint(u.Uid, 10, 32)
	gid, gerr := strconv.ParseUint(u.Gid, 10, 32)
	if uerr != nil || gerr != nil || uid == 0 || gid == 0 {
		return nil, fmt.Errorf("%w: system user %q is not unprivileged", errLinkIsolation, name)
	}
	// An empty group list drops every extra group, for example docker.
	return &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: []uint32{}}, nil
}

// checkDataDirClosed refuses to start when the link user could enter the server's data directory.
func checkDataDirClosed(dir string, cred *syscall.Credential) error {
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("%w: data directory is unreadable", errLinkIsolation)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	perm := info.Mode().Perm()
	if !ok || st.Uid == cred.Uid || perm&0o007 != 0 || (st.Gid == cred.Gid && perm&0o070 != 0) {
		return fmt.Errorf("%w: the data directory is open to other users, use mode 0750", errLinkIsolation)
	}
	return nil
}

// launchCaged starts the engine as the link user with a memory cap. Its only own directory is outside the
// data directory, and the binary is passed as an open file because the user cannot reach its path.
func launchCaged(ctx context.Context, cfg LinkConfig, dir string, data []byte, extraEnv ...string) (*engineProc, error) {
	cred, err := linkCred(cfg.User)
	if err != nil {
		return nil, err
	}
	if err := checkDataDirClosed(filepath.Dir(dir), cred); err != nil {
		return nil, err
	}
	bin, err := writeEngine(dir, data, 0o755)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(bin) //nolint:gosec // the verified copy written above
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	// The outer directory stays with the server, so the child cannot swap its own directory for a link.
	base, err := os.MkdirTemp("", "lrl")
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = os.RemoveAll(base) }
	run := filepath.Join(base, "run")
	if err := prepareLinkDir(base, run, cred); err != nil {
		cleanup()
		return nil, fmt.Errorf("%w: %w", errLinkIsolation, err)
	}
	cmd := exec.CommandContext(ctx, "/proc/self/exe", LinkChildCommand, strconv.Itoa(cfg.MemoryMaxBytes)) //nolint:gosec // this binary
	cmd.Dir = run
	cmd.ExtraFiles = []*os.File{f}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Credential: cred}
	// The soft limit makes the engine collect garbage before it reaches the hard one.
	extraEnv = append(extraEnv, "HOME="+run, "TMPDIR="+run, "GOMEMLIMIT="+strconv.Itoa(cfg.MemoryMaxBytes/4*3))
	p, err := startEngine(cfg.Engine, cmd, filepath.Join(run, "e.sock"), cred.Uid, cleanup, extraEnv...)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errLinkIsolation, err)
	}
	return p, nil
}

func prepareLinkDir(base, run string, cred *syscall.Credential) error {
	if err := os.Mkdir(run, 0o700); err != nil {
		return err
	}
	if err := os.Chown(run, int(cred.Uid), int(cred.Gid)); err != nil {
		return err
	}
	return os.Chmod(base, 0o711) //nolint:gosec // others may pass through to run, which only the link user can open
}

// RunLinkChild restricts this process and becomes the engine passed as file 3. It returns only when args
// do not ask for it, so main and tests call it first.
func RunLinkChild(args []string) {
	if len(args) != 2 || args[0] != LinkChildCommand {
		return
	}
	linkChild(args[1])
	os.Exit(linkCageExit)
}

// linkChild returns only when a step failed.
func linkChild(memory string) {
	// no_new_privs belongs to the thread that execs.
	runtime.LockOSThread()
	limit, err := strconv.ParseUint(memory, 10, 63)
	if err != nil || limit == 0 || os.Geteuid() == 0 {
		return
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return
	}
	// The server is shielded from the OOM killer; this child must not inherit that.
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("500"), 0o600)
	unix.CloseOnExec(3)
	// RLIMIT_DATA counts writable memory only; an address space limit would break the Go runtime.
	for res, v := range map[int]uint64{unix.RLIMIT_CORE: 0, unix.RLIMIT_DATA: limit} {
		if err := unix.Setrlimit(res, &unix.Rlimit{Cur: v, Max: v}); err != nil {
			return
		}
	}
	_ = unix.Exec("/proc/self/fd/3", []string{"engine"}, os.Environ())
}
