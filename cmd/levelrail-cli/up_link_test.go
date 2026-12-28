package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLinkDeployedFolder(t *testing.T) {
	dir := t.TempDir()
	var errb bytes.Buffer
	linkDeployedFolder(dir, "web", &errb)
	if name, _ := linkedAppNameIn(dir); name != "web" || errb.Len() == 0 {
		t.Fatalf("name = %q, stderr = %q", name, errb.String())
	}

	errb.Reset()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	linkDeployedFolder(dir, "other", &errb)
	linkDeployedFolder(sub, "other", &errb)
	if name, _ := linkedAppNameIn(sub); name != "web" || errb.Len() != 0 {
		t.Errorf("an existing link must stay: name = %q, stderr = %q", name, errb.String())
	}
}

func TestLinkDeployedFolderWithoutAFolderLinksNothing(t *testing.T) {
	t.Chdir(t.TempDir())
	var errb bytes.Buffer
	linkDeployedFolder("", "web", &errb)
	if name, _ := linkedAppNameIn("."); name != "" || errb.Len() != 0 {
		t.Fatalf("name = %q, stderr = %q", name, errb.String())
	}
}
