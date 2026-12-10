//go:build !windows

package ingress

import (
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestSealFDsSetsCloseOnExec(t *testing.T) {
	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil {
		t.Fatal(err)
	}
	defer func() { closeFD(p[0]); closeFD(p[1]) }()
	flags := func() int {
		v, err := unix.FcntlInt(uintptr(p[0]), unix.F_GETFD, 0)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if flags()&unix.FD_CLOEXEC != 0 {
		t.Fatal("pipe already close-on-exec")
	}
	sealFDs(p[0], 1)
	if flags()&unix.FD_CLOEXEC == 0 {
		t.Fatal("descriptor would still be inherited by a child")
	}
}
