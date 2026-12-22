//go:build linux

package core_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/glincker/levelrail/coreapi/corev1"
	"github.com/glincker/levelrail/internal/core/fakecore"
)

const envProbe = "LR_TEST_LINK_PROBE"

// probeCage runs inside the caged child and reports what it can reach.
func probeCage(l *fakecore.Link) {
	for len(l.Started().Links) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	report := func(kind, detail string) {
		_, _ = l.Ask(context.Background(), &corev1.LinkHostRequest{LinkId: "l1", Body: &corev1.LinkHostRequest_ReportEvent{ReportEvent: &corev1.LinkEvent{Kind: kind, Detail: detail}}})
	}
	denied := func(err error) string {
		if os.IsPermission(err) {
			return "denied"
		}
		return fmt.Sprint(err)
	}
	secret := os.Getenv(envProbe)
	groups, _ := unix.Getgroups()
	var lim unix.Rlimit
	_ = unix.Getrlimit(unix.RLIMIT_DATA, &lim)
	var nproc unix.Rlimit
	_ = unix.Getrlimit(unix.RLIMIT_NPROC, &nproc)
	nnp, _ := unix.PrctlRetInt(unix.PR_GET_NO_NEW_PRIVS, 0, 0, 0, 0)
	_, keyErr := os.ReadFile(secret) //nolint:gosec // test path
	_, envErr := os.ReadFile(fmt.Sprintf("/proc/%d/environ", os.Getppid()))
	_, dirErr := os.ReadDir(filepath.Dir(secret))
	own := "ok"
	if err := os.WriteFile("probe", nil, 0o600); err != nil {
		own = err.Error()
	}
	big := "refused"
	if m, err := unix.Mmap(-1, 0, 1<<30, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE); err == nil {
		big = "allowed"
		_ = unix.Munmap(m)
	}
	report("root", strconv.FormatBool(os.Geteuid() == 0))
	report("groups", strconv.Itoa(len(groups)))
	report("master key", denied(keyErr))
	report("parent environ", denied(envErr))
	report("data dir", denied(dirErr))
	report("memory", strconv.FormatUint(lim.Cur, 10))
	report("no_new_privs", strconv.Itoa(nnp))
	report("big allocation", big)
	report("own dir", own)
	report("processes", strconv.FormatUint(nproc.Cur, 10))
	cg, _ := os.ReadFile("/proc/self/cgroup")
	report("cgroup", string(cg))
	// Both hold the output pipe open; the second one also leaves the process group.
	for i, attr := range []*syscall.SysProcAttr{nil, {Setsid: true}} {
		c := exec.Command("/bin/sleep", "300")
		c.Stderr, c.SysProcAttr = os.Stderr, attr
		detail := ""
		if err := c.Start(); err != nil {
			detail = err.Error()
		} else {
			detail = strconv.Itoa(c.Process.Pid)
		}
		report("child "+strconv.Itoa(i), detail)
	}
	report("done", "")
}
