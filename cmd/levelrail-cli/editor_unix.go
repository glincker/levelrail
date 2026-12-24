//go:build !windows

package main

import "os/exec"

func defaultEditor() string { return "vi" }

func editorCommand(editor, path string) *exec.Cmd {
	return exec.Command("sh", "-c", editor+` "$1"`, "edit", path) //nolint:gosec,noctx // the operator chose this editor command; it must not time out
}
