package backup

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A restorer built without Fences restarts a database container unfenced.
func TestEveryRestorerIsBuiltWithFences(t *testing.T) {
	built := regexp.MustCompile(`backup\.ContainerRestorer\{[^}]*\}`)
	for _, root := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path) //nolint:gosec // walks this repository's own sources
			if err != nil {
				return err
			}
			for _, lit := range built.FindAllString(string(src), -1) {
				if !strings.Contains(lit, "Fences:") {
					t.Errorf("%s: %s is missing Fences", path, lit)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
