package kodriver

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/build"
)

// replaceOutsideContext refuses a go.mod replace that points at a filesystem path leaving the context, since ko would compile it into the image.
func replaceOutsideContext(ctxDir string) error {
	f, err := os.Open(filepath.Join(ctxDir, "go.mod")) //nolint:gosec // go.mod inside the build context, read only
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	realCtx, err := filepath.EvalSymlinks(ctxDir)
	if err != nil {
		return fmt.Errorf("ko: resolve build context: %w", err)
	}
	inBlock := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case inBlock && line == ")":
			inBlock = false
			continue
		case line == "replace (":
			inBlock = true
			continue
		case strings.HasPrefix(line, "replace "):
			line = strings.TrimSpace(strings.TrimPrefix(line, "replace"))
		case !inBlock:
			continue
		}
		_, rhs, ok := strings.Cut(line, "=>")
		if !ok {
			continue
		}
		fields := strings.Fields(rhs)
		if len(fields) == 0 {
			continue
		}
		target := strings.Trim(fields[0], "\"`")
		if !isFilesystemPath(target) {
			continue
		}
		abs := target
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(realCtx, abs)
		}
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			abs = resolved
		}
		if rel, err := filepath.Rel(realCtx, abs); err != nil || !filepath.IsLocal(rel) && rel != "." {
			return fmt.Errorf("%w: go.mod replace %q points outside the build context", build.ErrDriverUnsupported, target)
		}
	}
	// Fail closed: a replace past an unreadable line was never checked.
	if err := sc.Err(); err != nil {
		return fmt.Errorf("ko: read go.mod: %w", err)
	}
	return nil
}

func isFilesystemPath(p string) bool {
	return p == "." || p == ".." || strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") || filepath.IsAbs(p)
}
