package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Plain data must never be staged next to the archive, which may be a shared or synced disk.
func TestExportStagesOnlyInThePrivateFolder(t *testing.T) {
	e, f := runningVM(t)
	dest := filepath.Join(t.TempDir(), "out.tar")
	var atDest, private []string
	f.hook = func(line string) {
		if strings.Contains(line, "tar -C") {
			atDest, _ = filepath.Glob(filepath.Join(filepath.Dir(dest), ".vm-*"))
			private, _ = filepath.Glob(filepath.Join(e.dataDir, ".vm-export-*"))
		}
	}
	if code, _, errs := runVMCmd(e, nil, "export", dest); code != exitOK {
		t.Fatalf("code=%d err=%q", code, errs)
	}
	if len(atDest) != 0 || len(private) != 1 {
		t.Fatalf("at destination %v, private %v", atDest, private)
	}
}
