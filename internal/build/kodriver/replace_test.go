package kodriver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplaceOutsideContextLongLineFailsClosed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mod := "module x\n// " + strings.Repeat("a", 70<<10) + "\nreplace y => ../outside\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := replaceOutsideContext(dir); err == nil {
		t.Fatal("an unreadable go.mod line must refuse the build")
	}
}
