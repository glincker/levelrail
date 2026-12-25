//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/glincker/levelrail/internal/localmode"
)

// runningProcess opens pid and returns the handle only while the process has not exited.
func runningProcess(pid int) (windows.Handle, bool) {
	if pid <= 0 {
		return 0, false
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) //nolint:gosec // a positive process id
	if err != nil {
		return 0, false
	}
	if ev, err := windows.WaitForSingleObject(h, 0); err != nil || ev != uint32(windows.WAIT_TIMEOUT) {
		_ = windows.CloseHandle(h)
		return 0, false
	}
	return h, true
}

// sameImage reports whether h runs an executable with this one's name.
func sameImage(h windows.Handle) bool {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf)) //nolint:gosec // fixed small size
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return false
	}
	self, err := os.Executable()
	return err == nil && strings.EqualFold(filepath.Base(windows.UTF16ToString(buf[:n])), filepath.Base(self))
}

// Windows reuses process ids quickly, so a bare pid match is not enough.
func processAlive(pid int) bool {
	h, ok := runningProcess(pid)
	if !ok {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	return sameImage(h)
}

// supervisorAlive rejects a process created after the state was written: it only reuses the pid.
func supervisorAlive(st localmode.State) bool {
	if st.Started.IsZero() {
		return processAlive(st.PID)
	}
	h, ok := runningProcess(st.PID)
	if !ok {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	return localmode.StartedBefore(st.PID, st.Started)
}

// terminateProcess leaves a request the supervisor polls: Windows has no SIGTERM.
func terminateProcess(_ int, dataDir string) error {
	if err := os.WriteFile(filepath.Join(dataDir, devStopFileName), nil, 0o600); err != nil {
		return fmt.Errorf("write stop request: %w", err)
	}
	return nil
}

// childProcAttr gives the child its own process group, so it can be sent CTRL_BREAK.
func childProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

var generateConsoleCtrlEvent = syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")

// interruptProcess sends CTRL_BREAK, which the Go child receives as os.Interrupt.
func interruptProcess(p *os.Process) error {
	if ok, _, err := generateConsoleCtrlEvent.Call(uintptr(syscall.CTRL_BREAK_EVENT), uintptr(p.Pid)); ok == 0 {
		return fmt.Errorf("interrupt pid %d: %w", p.Pid, err)
	}
	return nil
}

var devJob = sync.OnceValues(func() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create job object: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil { //nolint:gosec // documented Win32 calling convention
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("configure job object: %w", err)
	}
	return job, nil
})

// superviseChild ties pid and its descendants to this process's lifetime.
func superviseChild(pid int) error {
	job, err := devJob()
	if err != nil {
		return err
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid)) //nolint:gosec // pid of a process just started
	if err != nil {
		return fmt.Errorf("open pid %d: %w", pid, err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		return fmt.Errorf("add pid %d to job object: %w", pid, err)
	}
	return nil
}
