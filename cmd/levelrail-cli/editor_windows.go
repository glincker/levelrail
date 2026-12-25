//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

// system32 names a Windows program by full path, so the current folder cannot supply it.
func system32(name string) string {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		dir = filepath.Join(os.Getenv("SystemRoot"), "System32")
	}
	return filepath.Join(dir, name)
}

func defaultEditor() string { return `"` + system32("notepad.exe") + `"` }

// editorCommand writes the command line itself: cmd does not parse Go's argument quoting.
// The environment stops cmd from looking for the editor in the current folder first.
func editorCommand(editor, path string) *exec.Cmd {
	cmd := exec.Command(system32("cmd.exe")) //nolint:gosec,noctx // the operator chose this editor command; it must not time out
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /d /s /c "` + editor + ` "` + path + `""`}
	cmd.Env = append(os.Environ(), "NoDefaultCurrentDirectoryInExePath=1")
	return cmd
}
