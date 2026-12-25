//go:build windows

package main

import (
	"os"
	"os/exec"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

const envConsoleHelper = "TEST_CONSOLE_HELPER"

// TestConsoleHelper is not a test: it runs in a process that has a hidden console of its own.
func TestConsoleHelper(t *testing.T) {
	if os.Getenv(envConsoleHelper) == "" {
		t.Skip("run by TestEnableConsoleANSI")
	}
	con, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = con.Close() }()
	mode := func() (m uint32) {
		if err := windows.GetConsoleMode(windows.Handle(con.Fd()), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	legacy := mode() &^ windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	if err := windows.SetConsoleMode(windows.Handle(con.Fd()), legacy); err != nil {
		t.Fatal(err)
	}
	restore := enableConsoleANSI(con, con)
	if mode()&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING == 0 {
		t.Error("escape sequences are still printed as text")
	}
	restore()
	if got := mode(); got != legacy {
		t.Errorf("mode after restore = %#x, want %#x", got, legacy)
	}
}

func TestEnableConsoleANSI(t *testing.T) {
	c := exec.Command(os.Args[0], "-test.run=^TestConsoleHelper$") //nolint:gosec // this test binary
	c.Env = append(os.Environ(), envConsoleHelper+"=1")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
