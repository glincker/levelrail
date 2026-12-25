//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// There is no sh or vi on a stock Windows machine.
func TestEditorRunsWithoutSh(t *testing.T) {
	if got := pickEditor(func(string) (string, bool) { return "", false }); !strings.EqualFold(got, `"`+os.Getenv("SystemRoot")+`\System32\notepad.exe"`) {
		t.Errorf("default editor = %q", got)
	}
	dir := filepath.Join(t.TempDir(), "with space")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	editor, target := filepath.Join(dir, "ed.cmd"), filepath.Join(dir, "doc.yaml")
	if err := os.WriteFile(editor, []byte("@echo edited>>%1\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", os.Getenv("SystemRoot")+`\System32`)
	if err := editorRunner(`"`+editor+`"`, target); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || len(got) == 0 { //nolint:gosec // test temp file
		t.Errorf("editor did not write the file: %v", err)
	}
}

// A cloned repo must not be able to supply the shell or the editor.
func TestEditorIgnoresPlantedPrograms(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	// Some shells set this already, which would hide a missing guard here.
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "1")
	if err := os.Unsetenv("NoDefaultCurrentDirectoryInExePath"); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(cwd, "ran")
	for _, name := range []string{"planted.cmd", "cmd.bat"} {
		if err := os.WriteFile(filepath.Join(cwd, name), []byte("@echo x>ran\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", os.Getenv("SystemRoot")+`\System32`)
	if err := editorRunner("planted", filepath.Join(cwd, "doc.yaml")); err == nil {
		t.Error("a program from the current folder ran as the editor")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("planted program ran")
	}
	if got := editorCommand("planted", "p").Path; !strings.EqualFold(got, os.Getenv("SystemRoot")+`\System32\cmd.exe`) {
		t.Errorf("shell = %q", got)
	}
}
