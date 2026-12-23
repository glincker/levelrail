//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// processAlive keeps status and a second start honest; 259 is STILL_ACTIVE.
func processAlive(pid int) bool {
	const queryLimitedInformation, stillActive = 0x1000, 259
	h, err := syscall.OpenProcess(queryLimitedInformation, false, uint32(pid)) //nolint:gosec // pid comes from our own state file
	if err != nil {
		return false
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == stillActive
}

// terminateProcess leaves a request the supervisor polls: Windows has no SIGTERM.
func terminateProcess(_ int, dataDir string) error {
	if err := os.WriteFile(filepath.Join(dataDir, devStopFileName), nil, 0o600); err != nil {
		return fmt.Errorf("write stop request: %w", err)
	}
	return nil
}

// prepareChild gives the child its own process group, so it can be sent CTRL_BREAK.
func prepareChild(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

var generateConsoleCtrlEvent = syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")

// interruptProcess sends CTRL_BREAK, which the Go child receives as os.Interrupt.
func interruptProcess(p *os.Process) error {
	if ok, _, err := generateConsoleCtrlEvent.Call(uintptr(syscall.CTRL_BREAK_EVENT), uintptr(p.Pid)); ok == 0 {
		return fmt.Errorf("interrupt pid %d: %w", p.Pid, err)
	}
	return nil
}
