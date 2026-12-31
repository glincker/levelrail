// Package casecheck finds file name case mistakes that work on a Mac and fail on a Linux server.
package casecheck

import (
	"bufio"
	"context"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Finding is one name whose case or letter encoding does not match the file.
type Finding struct {
	File string
	Line int
	// Wrote is the name as written or tracked, Actual the name the file really has.
	Wrote  string
	Actual string
}

const maxSourceBytes = 1 << 20

var sourceExts = []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"}

var importRe = regexp.MustCompile(`(?:\bfrom\s+|\bimport\s+|\brequire\(\s*|\bimport\(\s*)['"](\.\.?/[^'"\n]*)['"]`)

// Tracked compares the names Git tracks with the names on disk, both relative to the uploaded folder.
func Tracked(tracked, files []string) []Finding {
	// ref: d1d42cb3a1df
	onDisk := lowered(files)
	exact := set(files)
	seen := map[string]string{}
	var out []Finding
	for _, name := range tracked {
		key := fold(name)
		if other, ok := seen[key]; ok && other != name {
			out = append(out, Finding{File: name, Wrote: name, Actual: other})
			continue
		}
		seen[key] = name
		if actual, ok := onDisk[key]; ok && !exact[name] {
			out = append(out, Finding{File: actual, Wrote: name, Actual: actual})
		}
	}
	return out
}

// Imports reads relative JavaScript and TypeScript imports. It stops at maxFiles or when ctx ends,
// and says nothing about an import it cannot resolve at all.
func Imports(ctx context.Context, root string, files []string, maxFiles int) []Finding {
	exact, onDisk := set(files), lowered(files)
	var out []Finding
	read := 0
	for _, name := range files {
		if !slices.Contains(sourceExts, path.Ext(name)) {
			continue
		}
		if read >= maxFiles || ctx.Err() != nil {
			break
		}
		read++
		f, err := os.Open(filepath.Join(root, filepath.FromSlash(name))) //nolint:gosec // a file of the folder being uploaded
		if err != nil {
			continue
		}
		s := bufio.NewScanner(io.LimitReader(f, maxSourceBytes))
		s.Buffer(nil, maxSourceBytes)
		for line := 1; s.Scan(); line++ {
			if t := strings.TrimSpace(s.Text()); strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") {
				continue
			}
			for _, m := range importRe.FindAllStringSubmatch(s.Text(), -1) {
				if actual := wrongCase(path.Join(path.Dir(name), m[1]), exact, onDisk); actual != "" {
					out = append(out, Finding{File: name, Line: line, Wrote: m[1], Actual: actual})
				}
			}
		}
		_ = f.Close()
	}
	return out
}

// wrongCase returns the real file when the target exists only under another case.
func wrongCase(target string, exact map[string]bool, onDisk map[string]string) string {
	candidates := []string{target}
	for _, ext := range append([]string{".json"}, sourceExts...) {
		candidates = append(candidates, target+ext, target+"/index"+ext)
	}
	// TypeScript sources are imported under the name they compile to.
	if stem, ok := strings.CutSuffix(target, ".js"); ok {
		candidates = append(candidates, stem+".ts", stem+".tsx")
	}
	for _, c := range candidates {
		if exact[c] {
			return ""
		}
	}
	for _, c := range candidates {
		if actual, ok := onDisk[fold(c)]; ok {
			return actual
		}
	}
	return ""
}

func set(names []string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// fold matches names that differ only by case or by how an accented letter is encoded.
func fold(name string) string { return strings.ToLower(norm.NFC.String(name)) }

func lowered(names []string) map[string]string {
	m := make(map[string]string, len(names))
	for _, n := range names {
		m[fold(n)] = n
	}
	return m
}
