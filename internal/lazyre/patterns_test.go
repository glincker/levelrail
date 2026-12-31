package lazyre

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var literalPattern = regexp.MustCompile("lazyre\\.New\\(`([^`]*)`\\)")

// Lazy patterns only fail on first use, so compile every raw literal in internal/ here.
func TestEveryRawPatternCompiles(t *testing.T) {
	root := os.DirFS("..")
	checked := 0
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := fs.ReadFile(root, path)
		if err != nil {
			return err
		}
		for _, m := range literalPattern.FindAllStringSubmatch(string(src), -1) {
			if _, err := regexp.Compile(m[1]); err != nil {
				t.Errorf("%s: %v", path, err)
			}
			checked++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no lazy patterns found")
	}
}
