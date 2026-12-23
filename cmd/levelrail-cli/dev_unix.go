//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func terminateProcess(pid int, _ string) error {
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return fmt.Errorf("signal pid %d: %w", pid, err)
	}
	return nil
}

func childProcAttr() *syscall.SysProcAttr { return nil }

func interruptProcess(p *os.Process) error {
	if err := p.Signal(os.Interrupt); err != nil {
		return fmt.Errorf("interrupt pid %d: %w", p.Pid, err)
	}
	return nil
}
