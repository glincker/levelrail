//go:build linux

package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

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

// launchCaged starts the engine as the link user with memory and process caps. Its only own directory is outside the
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

	tree, err := newLinkTree(cfg, dir, cred.Uid)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errLinkIsolation, err)
	}
	// The outer directory stays with the server, so the child cannot swap its own directory for a link.
	base, err := os.MkdirTemp("", "lrl")
	if err != nil {
		tree.close()
		return nil, err
	}
	cleanup := func() { tree.close(); _ = os.RemoveAll(base) }
	run := filepath.Join(base, "run")
	if err := prepareLinkDir(base, run, cred); err != nil {
		cleanup()
		return nil, fmt.Errorf("%w: %w", errLinkIsolation, err)
	}
	cmd := exec.CommandContext(ctx, "/proc/self/exe", LinkChildCommand, strconv.Itoa(cfg.MemoryMaxBytes), strconv.Itoa(cfg.ProcsMax)) //nolint:gosec // this binary
	cmd.Dir = run
	cmd.ExtraFiles = []*os.File{f}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Credential: cred, Pdeathsig: syscall.SIGKILL}
	if tree.dir != nil {
		cmd.SysProcAttr.UseCgroupFD, cmd.SysProcAttr.CgroupFD = true, int(tree.dir.Fd())
	}
	cmd.Cancel = func() error { tree.kill(cmd.Process.Pid); return nil }
	// The soft limit makes the engine collect garbage before it reaches the hard one.
	extraEnv = append(extraEnv, "HOME="+run, "TMPDIR="+run, "GOMEMLIMIT="+strconv.Itoa(cfg.MemoryMaxBytes/4*3))
	// Go aborts when it cannot start a thread, so a large machine must not use up the process cap.
	if procs := max(1, cfg.ProcsMax/4); runtime.NumCPU() > procs {
		extraEnv = append(extraEnv, "GOMAXPROCS="+strconv.Itoa(procs))
	}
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
	if len(args) != 3 || args[0] != LinkChildCommand {
		return
	}
	linkChild(args[1], args[2])
	os.Exit(linkCageExit)
}

// linkChild returns only when a step failed.
func linkChild(memory, procs string) {
	// no_new_privs belongs to the thread that execs.
	runtime.LockOSThread()
	limit, err := strconv.ParseUint(memory, 10, 63)
	nproc, perr := strconv.ParseUint(procs, 10, 31)
	if err != nil || perr != nil || limit == 0 || nproc == 0 || os.Geteuid() == 0 {
		return
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return
	}
	// The server is shielded from the OOM killer; this child must not inherit that.
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("500"), 0o600)
	unix.CloseOnExec(3)
	// RLIMIT_DATA counts writable memory only; an address space limit would break the Go runtime.
	for res, v := range map[int]uint64{unix.RLIMIT_CORE: 0, unix.RLIMIT_DATA: limit, unix.RLIMIT_NPROC: nproc} {
		if err := unix.Setrlimit(res, &unix.Rlimit{Cur: v, Max: v}); err != nil {
			return
		}
	}
	_ = unix.Exec("/proc/self/fd/3", []string{"engine"}, os.Environ())
}

const cgroupRoot = "/sys/fs/cgroup"

// linkTree is every process of the link role: a cgroup of its own where the server may create one,
// else the process group plus whatever the link user runs in the server's cgroup.
type linkTree struct {
	uid  uint32
	wait time.Duration
	path string
	dir  *os.File
}

// newLinkTree clears leftovers of an earlier process and applies the shared limits. It falls back only when
// this host offers no usable cgroup; a cgroup that cannot be limited is an error.
func newLinkTree(cfg LinkConfig, dir string, uid uint32) (*linkTree, error) {
	t := &linkTree{uid: uid, wait: cfg.Engine.StopGrace}
	if t.wait <= 0 {
		t.wait = defaultStopGrace
	}
	if !t.killStrays() {
		return nil, errors.New("processes of an earlier run did not stop")
	}
	path := linkCgroup(dir)
	if path == "" {
		return t, nil
	}
	if err := removeCgroup(path, t.wait); err != nil {
		return nil, fmt.Errorf("earlier control group is still in use: %w", err)
	}
	err := os.Mkdir(path, 0o755) //nolint:gosec // cgroup directories are world readable
	if errors.Is(err, unix.EROFS) || errors.Is(err, fs.ErrPermission) {
		return t, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(path, "cgroup.kill")); errors.Is(err, fs.ErrNotExist) {
		return t, os.Remove(path) // kernel before 5.14
	}
	t.path = path
	if err := t.limit(cfg); err != nil {
		t.close()
		return nil, err
	}
	return t, nil
}

func (t *linkTree) limit(cfg LinkConfig) error {
	for _, l := range []struct{ file, value string }{
		{"memory.max", strconv.Itoa(cfg.MemoryMaxBytes)},
		{"memory.swap.max", "0"},
		{"memory.oom.group", "1"},
		{"pids.max", strconv.Itoa(cfg.ProcsMax)},
	} {
		err := writeCgroup(t.path, l.file, l.value)
		// Kernels without swap accounting have no swap file to write.
		if err != nil && (l.file != "memory.swap.max" || !errors.Is(err, fs.ErrNotExist)) {
			return err
		}
	}
	var err error
	t.dir, err = os.Open(t.path)
	return err
}

// kill stops every process of the role; pid is the first one, which leads its own process group.
func (t *linkTree) kill(pid int) {
	if t.path != "" && writeCgroup(t.path, "cgroup.kill", "1") == nil {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	t.killStrays()
}

func (t *linkTree) close() {
	if t.dir != nil {
		_ = t.dir.Close()
	}
	if t.path != "" {
		_ = removeCgroup(t.path, t.wait)
	}
}

// killStrays kills what left the process group, and reports whether nothing is left.
func (t *linkTree) killStrays() bool {
	own, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return false
	}
	for deadline := time.Now().Add(t.wait); ; time.Sleep(5 * time.Millisecond) {
		procs, err := os.ReadDir("/proc")
		if err != nil {
			return false
		}
		left := false
		for _, e := range procs {
			if pid, err := strconv.Atoi(e.Name()); err == nil && killIfStray(pid, t.uid, own) {
				left = true
			}
		}
		if !left {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// killIfStray kills pid if the link user runs it in the server's own cgroup; containers have their own.
func killIfStray(pid int, uid uint32, own []byte) bool {
	// Taking the handle before the checks keeps a reused pid safe.
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	defer func() { _ = p.Release() }()
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	status, err := os.ReadFile(filepath.Join(proc, "status")) //nolint:gosec // numeric proc entry
	if err != nil || !bytes.Contains(status, []byte("\nUid:\t"+strconv.FormatUint(uint64(uid), 10)+"\t")) || bytes.Contains(status, []byte("\nState:\tZ")) {
		return false
	}
	if cg, err := os.ReadFile(filepath.Join(proc, "cgroup")); err != nil || !bytes.Equal(cg, own) { //nolint:gosec // numeric proc entry
		return false
	}
	return p.Kill() == nil
}

// linkCgroup names the role's cgroup, next to the server's own because a cgroup that holds processes cannot
// limit children. It is empty when cgroup v2 or its memory and process limits are not available there.
func linkCgroup(dir string) string {
	var st unix.Statfs_t
	if unix.Statfs(cgroupRoot, &st) != nil || st.Type != unix.CGROUP2_SUPER_MAGIC {
		return ""
	}
	raw, err := os.ReadFile("/proc/self/cgroup")
	own, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "0::/")
	if err != nil || !ok || strings.Contains(own, "..") {
		return ""
	}
	parent := filepath.Join(cgroupRoot, filepath.Dir("/"+own))
	on, err := os.ReadFile(filepath.Join(parent, "cgroup.subtree_control")) //nolint:gosec // kernel path
	if have := strings.Fields(string(on)); err != nil || !slices.Contains(have, "memory") || !slices.Contains(have, "pids") {
		return ""
	}
	sum := sha256.Sum256([]byte(dir))
	return filepath.Join(parent, "levelrail-link-"+hex.EncodeToString(sum[:6]))
}

func writeCgroup(path, file, value string) error {
	return os.WriteFile(filepath.Join(path, file), []byte(value), 0o600)
}

// removeCgroup kills whatever runs in the cgroup and removes it.
func removeCgroup(path string, wait time.Duration) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	_ = writeCgroup(path, "cgroup.kill", "1")
	for deadline := time.Now().Add(wait); ; time.Sleep(5 * time.Millisecond) {
		err := unix.Rmdir(path)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
	}
}

// sweepLinkTree stops what a killed server left in the role's cgroup. A failure shows at the next launch.
func sweepLinkTree(dir string, wait time.Duration) {
	if path := linkCgroup(dir); path != "" {
		_ = removeCgroup(path, wait)
	}
}
