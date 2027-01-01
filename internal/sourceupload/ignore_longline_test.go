package sourceupload

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanLongIgnoreLineKeepsLaterPatterns(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, body := range map[string]string{
		".gitignore":  "# " + strings.Repeat("a", 70<<10) + "\n.env\nprivate.txt\n",
		".env":        "A=1",
		"private.txt": "x",
		"main.go":     "package main",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := Scan(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range plan.Files {
		if f.Path == ".env" || f.Path == "private.txt" {
			t.Fatalf("%s was packed", f.Path)
		}
	}
}
