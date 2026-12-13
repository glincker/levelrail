package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundleInstallerFallsBackWhenBundleScriptLacksBundleFlag(t *testing.T) {
	bdir, priv := t.TempDir(), t.TempDir()
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(bdir, "install.sh"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("#!/bin/sh\ncase $1 in --help) ;; esac\n")
	path, which, err := bundleInstaller(bdir, priv, []byte("#!/bin/sh\n# embedded\n"))
	if err != nil || path != filepath.Join(priv, "cli-install.sh") || !strings.Contains(which, "embedded") {
		t.Fatalf("old script: %q %q %v", path, which, err)
	}
	write("#!/bin/sh\n\t--bundle=*) X ;;\n")
	path, _, err = bundleInstaller(bdir, priv, nil)
	if err != nil || path != filepath.Join(bdir, "install.sh") {
		t.Fatalf("new script: %q %v", path, err)
	}
}
