package lockcheck

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheck(t *testing.T) {
	npm := func(extra string) string {
		return `{"packages":{"node_modules/esbuild":{"optionalDependencies":{"@esbuild/darwin-arm64":"1","@esbuild/linux-x64":"1"}},` +
			`"node_modules/@esbuild/darwin-arm64":{}` + extra + `}}`
	}
	for name, tc := range map[string]struct {
		file, body string
		want       int
	}{
		"gem mac only": {gemLock, "PLATFORMS\n  arm64-darwin-23\n\nDEPENDENCIES\n  rails\n", 1},
		"gem mixed":    {gemLock, "PLATFORMS\n  arm64-darwin-23\n  x86_64-linux\n", 0},
		"gem ruby":     {gemLock, "PLATFORMS\n  ruby\n", 0},
		"npm mac only": {npmLock, npm(""), 1},
		"npm both":     {npmLock, npm(`,"node_modules/@esbuild/linux-x64":{}`), 0},
		"npm no opt":   {npmLock, `{"packages":{"node_modules/a":{}}}`, 0},
		"damaged":      {npmLock, "{", 0},
	} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, tc.file), []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := Check(root, []string{tc.file}, 1<<20); len(got) != tc.want {
			t.Errorf("%s: %+v", name, got)
		}
		if got := Check(root, []string{tc.file}, 3); got != nil {
			t.Errorf("%s: size cap ignored", name)
		}
	}
}
