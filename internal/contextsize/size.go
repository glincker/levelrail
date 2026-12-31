// Package contextsize measures a Docker build context as the builder would see it, after .dockerignore.
package contextsize

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/moby/patternmatcher"
	"github.com/moby/patternmatcher/ignorefile"
)

const topPaths = 5

// Path is one top level entry of the context and the bytes it sends.
type Path struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Dir   bool   `json:"dir"`
}

// Report is the size of a build context, ignored paths left out.
type Report struct {
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
	Top   []Path `json:"top"`
}

// ignoreMatcher reads <dockerfile>.dockerignore, else .dockerignore, as BuildKit does.
func ignoreMatcher(dir, dockerfilePath string) (*patternmatcher.PatternMatcher, error) {
	var names []string
	if dockerfilePath != "" {
		names = append(names, dockerfilePath+".dockerignore")
	}
	names = append(names, filepath.Join(dir, ".dockerignore"))
	for _, name := range names {
		f, err := os.Open(name) //nolint:gosec // the ignore file of the context being built
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("contextsize: open ignore file: %w", err)
		}
		patterns, err := ignorefile.ReadAll(f)
		_ = f.Close()
		if err != nil {
			return nil, fmt.Errorf("contextsize: read ignore file: %w", err)
		}
		return patternmatcher.New(patterns)
	}
	return patternmatcher.New(nil)
}

// Measure walks dir and counts the files the build would send. Unreadable entries are skipped.
func Measure(ctx context.Context, dir, dockerfilePath string) (Report, error) {
	var out Report
	pm, err := ignoreMatcher(dir, dockerfilePath)
	if err != nil {
		return out, err
	}
	top := map[string]*Path{}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if walkErr != nil {
			if path == dir {
				return walkErr
			}
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == "." {
			return err
		}
		ignored, err := pm.MatchesOrParentMatches(rel)
		if err != nil {
			return err
		}
		if ignored {
			// A "!" pattern can bring back a child of an ignored folder.
			if d.IsDir() && !pm.Exclusions() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		name, _, nested := strings.Cut(filepath.ToSlash(rel), "/")
		p := top[name]
		if p == nil {
			p = &Path{Name: name, Dir: nested}
			top[name] = p
		}
		p.Bytes += info.Size()
		out.Bytes += info.Size()
		out.Files++
		return nil
	})
	if err != nil {
		return Report{}, fmt.Errorf("contextsize: walk build context: %w", err)
	}
	for _, p := range top {
		out.Top = append(out.Top, *p)
	}
	slices.SortFunc(out.Top, func(a, b Path) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), strings.Compare(a.Name, b.Name))
	})
	out.Top = out.Top[:min(len(out.Top), topPaths)]
	return out, nil
}

func sizeText(b int64) string {
	mb := float64(b) / (1 << 20)
	if mb >= 1024 {
		return fmt.Sprintf("%.1f GB", mb/1024)
	}
	return fmt.Sprintf("%.1f MB", mb)
}

// Lines is the build log report. The second line appears only above warnBytes; 0 turns it off.
// The web build tab parses both lines (ContextSizeHint.tsx).
func (r Report) Lines(warnBytes int64) []string {
	line := fmt.Sprintf("build context: %s in %d files", sizeText(r.Bytes), r.Files)
	largest := make([]string, 0, len(r.Top))
	for _, p := range r.Top {
		name := p.Name
		if p.Dir {
			name += "/"
		}
		largest = append(largest, name+" ("+sizeText(p.Bytes)+")")
	}
	if len(largest) > 0 {
		line += "; largest: " + strings.Join(largest, ", ")
	}
	out := []string{line}
	if warnBytes > 0 && r.Bytes > warnBytes {
		out = append(out, fmt.Sprintf("build context is over %s: add large paths the build does not need to .dockerignore", sizeText(warnBytes)))
	}
	return out
}
