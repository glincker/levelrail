package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPipelinesImportCommand(t *testing.T) {
	none := func(string) (string, bool) { return "", false }
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	args := []string{"import", "github", "../../internal/ciimport/testdata/shop", "--out", dir}
	if code := runPipelines("lrail", args, &out, &errOut, none); code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	for _, f := range []string{"ci.yaml", "import-report.md", "import-report.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
	if code := runPipelines("lrail", append(args, "--force", "--strict"), &out, &errOut, none); code != exitValidation {
		t.Errorf("strict exit %d", code)
	}
	if code := runPipelines("lrail", []string{"import", "other", "x"}, &out, &errOut, none); code != exitUsage {
		t.Errorf("unknown source exit %d", code)
	}
}
